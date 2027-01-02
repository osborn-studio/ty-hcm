// 飞书连接层。两条官方接口的地址、格式和错误码都集中在这个文件，更换接口版本只改这里。
package feishu

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// 官方地址写死，不能用配置或环境变量更改，防止应用密钥被发到别处。测试只替换传输层。
const (
	authorizeAddress = "https://accounts.feishu.cn/open-apis/authen/v1/authorize" // 浏览器授权页。
	tokenAddress     = "https://accounts.feishu.cn/oauth/v3/token"                // 用登录码换访问令牌。
	personAddress    = "https://open.feishu.cn/open-apis/authen/v1/user_info"     // 查本人信息。
)

const (
	callTimeout = 3 * time.Second // 每次外呼的上限，两次合计小于服务的 10 秒总时限。
	replyLimit  = 64 << 10        // 应答正文上限，官方令牌只有几千字节。
)

// 外呼结果只分这几类，页面文字由服务层决定。错误文字会进日志，不含任何飞书返回的内容。
var (
	ErrCode        = errors.New("code")        // 登录码用过、过期或不属于本应用。
	ErrProof       = errors.New("proof")       // PKCE 与授权时登记的不符。
	ErrAccess      = errors.New("access")      // 应用没有对这个人开放。
	ErrSuspended   = errors.New("suspended")   // 飞书账号已离职或冻结。
	ErrTenant      = errors.New("tenant")      // 不是配置的企业。
	ErrUnreachable = errors.New("unreachable") // 超时、断线或飞书网关故障。
	ErrReply       = errors.New("reply")       // 应答格式不对，或应用配置有误。
)

// refusals 官方错误码的归类。没有列出的一律按应答异常处理，不放行。
var refusals = map[int]error{
	20003: ErrCode, 20004: ErrCode, 20024: ErrCode, 20065: ErrCode,
	20049: ErrProof, 20010: ErrAccess, 20021: ErrSuspended, 20022: ErrSuspended,
}

// identifier 编号和令牌只接受可见字符，避免把异常内容写进请求头或绑定记录。
var identifier = regexp.MustCompile(`^[!-~]+$`)

// Grant 页面提交的一次授权。
type Grant struct {
	Code     string // 登录码，只用一次。
	Verifier string // 浏览器方式的 PKCE 原文，客户端方式为空。
}

// Person 飞书确认的本人信息。姓名只给绑定页显示，不保存也不参与匹配。
type Person struct {
	OpenID    string // 应用内编号，绑定记录只认它。
	TenantKey string // 所属飞书企业。
	Name      string // 飞书姓名。
}

// CallError 记录哪一步失败及飞书错误码，用于日志排查。
type CallError struct {
	Kind   error  // 归类结果。
	Step   string // 出错的步骤。
	Code   int    // 飞书错误码，没有时为零。
	Status int    // HTTP 状态码，没有应答时为零。
}

// Error 只输出固定字段，不含地址、正文和个人信息。
func (e *CallError) Error() string {
	return fmt.Sprintf("step=%s kind=%v code=%d status=%d", e.Step, e.Kind, e.Code, e.Status)
}

// Unwrap 供上层按类别判断。
func (e *CallError) Unwrap() error { return e.Kind }

// client 只发两种请求，不保存令牌。
type client struct {
	cfg  Config       // 应用编号、密钥和回调地址。
	http *http.Client // 带时限、不跟随跳转。
}

// newClient 传输层为空时使用正式设置，测试可传入本机替身。
func newClient(cfg Config, rt http.RoundTripper) *client {
	if rt == nil {
		// 不读代理变量。不复用连接，标准库就没有机会自动重发换令牌请求。
		rt = &http.Transport{DisableKeepAlives: true, ForceAttemptHTTP2: true, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	}
	return &client{cfg: cfg, http: &http.Client{Transport: rt, Timeout: callTimeout,
		// 跳转目标不可信，原样返回后按异常应答处理。
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// authorizeURL 拼出飞书授权页地址，只申请确认身份，不申请任何额外权限。
func (c *client) authorizeURL(state, challenge string) string {
	q := url.Values{"client_id": {c.cfg.AppID}, "response_type": {"code"}, "redirect_uri": {c.cfg.callback()},
		"state": {state}, "code_challenge": {challenge}, "code_challenge_method": {"S256"}}
	return authorizeAddress + "?" + q.Encode()
}

// identify 先换令牌再查本人，令牌用完即丢。任何一步失败都不重试，登录码只能用一次。
func (c *client) identify(ctx context.Context, g Grant) (Person, error) {
	token, err := c.exchange(ctx, g)
	if err != nil {
		return Person{}, err
	}
	return c.person(ctx, token)
}

// tokenReply 换令牌应答中用到的字段。结果码用指针区分缺失和零。
type tokenReply struct {
	Code  *int   `json:"code"`         // 零表示成功。
	Token string `json:"access_token"` // 访问令牌。
}

// exchange 用登录码换访问令牌。浏览器方式才带回调地址和 PKCE 原文，客户端方式没有登记过这两项。
func (c *client) exchange(ctx context.Context, g Grant) (string, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {c.cfg.AppID}, "client_secret": {string(c.cfg.Secret)}, "code": {g.Code}}
	if g.Verifier != "" {
		form.Set("redirect_uri", c.cfg.callback())
		form.Set("code_verifier", g.Verifier)
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenAddress, strings.NewReader(form.Encode()))
	if err != nil {
		return "", &CallError{Kind: ErrReply, Step: "token"}
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out tokenReply
	status, err := c.send(r, "token", &out)
	// 网络故障和无法解析的正文已经归类。
	if err != nil {
		return "", err
	}
	return out.Token, verdict("token", status, out.Code, identifier.MatchString(out.Token))
}

// personReply 本人信息应答中用到的字段。
type personReply struct {
	Code *int `json:"code"` // 零表示成功。
	Data struct {
		OpenID    string `json:"open_id"`    // 应用内编号。
		TenantKey string `json:"tenant_key"` // 飞书企业。
		Name      string `json:"name"`       // 飞书姓名。
	} `json:"data"` // 本人信息。
}

// person 用访问令牌查本人信息。
func (c *client) person(ctx context.Context, token string) (Person, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, personAddress, nil)
	if err != nil {
		return Person{}, &CallError{Kind: ErrReply, Step: "person"}
	}
	r.Header.Set("Authorization", "Bearer "+token)
	var out personReply
	status, err := c.send(r, "person", &out)
	if err != nil {
		return Person{}, err
	}
	// 编号要写进绑定记录，长度同时受数据库列限制。
	valid := identifier.MatchString(out.Data.OpenID) && len(out.Data.OpenID) <= 128 && out.Data.TenantKey != ""
	if err = verdict("person", status, out.Code, valid); err != nil {
		return Person{}, err
	}
	return Person{OpenID: out.Data.OpenID, TenantKey: out.Data.TenantKey, Name: out.Data.Name}, nil
}

// send 发送一次请求并解析有限长度的正文。原始错误可能带地址，不向外返回。
func (c *client) send(r *http.Request, step string, out any) (int, error) {
	res, err := c.http.Do(r)
	if err != nil {
		return 0, &CallError{Kind: ErrUnreachable, Step: step}
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, replyLimit+1))
	// 读到一半断开同样是连接故障，网关错误页没有可用内容。
	if err != nil || res.StatusCode >= http.StatusInternalServerError {
		return 0, &CallError{Kind: ErrUnreachable, Step: step, Status: res.StatusCode}
	}
	if len(raw) > replyLimit || json.Unmarshal(raw, out) != nil {
		return 0, &CallError{Kind: ErrReply, Step: step, Status: res.StatusCode}
	}
	return res.StatusCode, nil
}

// verdict 只有状态码 200、结果码为零并且必需字段齐全才算成功。
func verdict(step string, status int, code *int, complete bool) error {
	if code != nil && *code != 0 {
		kind, known := refusals[*code]
		if !known {
			kind = ErrReply
		}
		return &CallError{Kind: kind, Step: step, Code: *code, Status: status}
	}
	if code == nil || status != http.StatusOK || !complete {
		return &CallError{Kind: ErrReply, Step: step, Status: status}
	}
	return nil
}
