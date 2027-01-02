// Package feishutest 在本机模拟飞书的换令牌和本人信息接口，只供测试引用，全部内容为合成数据。
package feishutest

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"
)

// 合成应用和企业，均不对应真实飞书配置。
const (
	AppID     = "cli_example"
	TenantKey = "tenant-example-a"
	PublicURL = "https://hr.example.com"
)

// 两步接口的名称，用来指定替换哪一步的应答。
const (
	StepToken  = "token"
	StepPerson = "person"
)

// Person 模拟飞书里的一名成员。
type Person struct {
	OpenID    string // 应用内编号。
	TenantKey string // 所属飞书企业。
	Name      string // 飞书姓名。
}

// Reply 替换某一步的应答，用来模拟故障。
type Reply struct {
	Status   int           // 状态码，零按 200 处理。
	Body     string        // 应答正文。
	Location string        // 跳转地址，非空时写入应答头。
	Delay    time.Duration // 应答前的等待。
}

// grant 一个已发出的登录码。
type grant struct {
	person    Person // 登录码属于谁。
	challenge string // 浏览器方式登记的摘要。
	redirect  string // 浏览器方式登记的回调地址。
	used      bool   // 已经换过令牌。
}

// Server 本机模拟服务，同时充当传输层，把官方地址的请求转到本机。
type Server struct {
	Secret  string // 随机应用密钥。
	target  *url.URL
	mu      sync.Mutex
	codes   map[string]*grant // 已发出的登录码。
	tokens  map[string]Person // 已发出的访问令牌。
	replies map[string]Reply  // 被替换的应答。
	calls   []string          // 收到的请求，格式为方法加原始地址。
	forms   []url.Values      // 换令牌请求的表单。
}

// New 启动模拟服务，测试结束时关闭。
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{Secret: rand.Text(), codes: map[string]*grant{}, tokens: map[string]Person{}, replies: map[string]Reply{}}
	web := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(web.Close)
	target, err := url.Parse(web.URL)
	// 本机地址由标准库生成，解析失败只可能是环境故障。
	if err != nil {
		t.Fatal(err)
	}
	s.target = target
	return s
}

// RoundTrip 记下产品代码实际请求的地址，再转给本机服务。不会访问外网。
func (s *Server) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.calls = append(s.calls, r.Method+" "+r.URL.String())
	s.mu.Unlock()
	// 保留原始地址供处理函数判断，只更换连接目标。
	next := r.Clone(r.Context())
	next.Header.Set("X-Original-Host", r.URL.Host)
	next.URL.Scheme, next.URL.Host = s.target.Scheme, s.target.Host
	return http.DefaultTransport.RoundTrip(next)
}

// Calls 返回目前收到的全部请求。
func (s *Server) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

// Form 返回最近一次换令牌的表单。
func (s *Server) Form() url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.forms) == 0 {
		return nil
	}
	return s.forms[len(s.forms)-1]
}

// Replace 替换某一步的应答，空应答表示恢复正常。
func (s *Server) Replace(step string, reply Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if reply == (Reply{}) {
		delete(s.replies, step)
		return
	}
	s.replies[step] = reply
}

// Issue 发出一个飞书客户端方式的登录码。
func (s *Server) Issue(p Person) string {
	return s.issue(&grant{person: p})
}

// IssueBrowser 按授权地址里的参数发出浏览器方式的登录码，与飞书一样记住摘要和回调地址。
func (s *Server) IssueBrowser(t testing.TB, p Person, authorize string) string {
	t.Helper()
	u, err := url.Parse(authorize)
	// 授权地址由服务器拼接，格式不对说明产品代码有误。
	if err != nil || u.Scheme+"://"+u.Host+u.Path != "https://accounts.feishu.cn/open-apis/authen/v1/authorize" {
		t.Fatalf("授权地址不对：%s", authorize)
	}
	q := u.Query()
	if q.Get("client_id") != AppID || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" {
		t.Fatal("授权地址缺少必要参数")
	}
	return s.issue(&grant{person: p, challenge: q.Get("code_challenge"), redirect: q.Get("redirect_uri")})
}

// issue 登记一个随机登录码。
func (s *Server) issue(g *grant) string {
	code := "code-" + rand.Text()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.codes[code] = g
	return code
}

// serve 只认两条官方地址，其余一律当作错误。
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	switch r.Method + " " + r.Header.Get("X-Original-Host") + r.URL.Path {
	case "POST accounts.feishu.cn/oauth/v3/token":
		s.answer(w, r, StepToken, s.exchange)
	case "GET open.feishu.cn/open-apis/authen/v1/user_info":
		s.answer(w, r, StepPerson, s.person)
	default:
		http.Error(w, "unexpected address", http.StatusNotFound)
	}
}

// answer 优先使用被替换的应答，等待期间客户端断开就不再写。
func (s *Server) answer(w http.ResponseWriter, r *http.Request, step string, normal http.HandlerFunc) {
	s.mu.Lock()
	reply, replaced := s.replies[step]
	s.mu.Unlock()
	if !replaced {
		normal(w, r)
		return
	}
	// 读完正文才能感知客户端断开。
	_ = r.ParseForm()
	select {
	case <-time.After(reply.Delay):
	case <-r.Context().Done():
		return
	}
	// 只有等待、没有替换正文时，按正常流程应答。
	if reply.Body == "" && reply.Status == 0 {
		normal(w, r)
		return
	}
	reply.send(w)
}

// send 写出替换后的应答。
func (r Reply) send(w http.ResponseWriter) {
	if r.Location != "" {
		w.Header().Set("Location", r.Location)
	}
	w.WriteHeader(max(r.Status, http.StatusOK))
	_, _ = w.Write([]byte(r.Body))
}

// exchange 按官方规则换令牌：登录码一次性，摘要和回调地址必须一致。
func (s *Server) exchange(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forms = append(s.forms, r.PostForm)
	code := s.refusal(r.PostForm)
	if code != 0 {
		w.WriteHeader(http.StatusBadRequest)
		write(w, map[string]any{"code": code, "error": "invalid_grant", "error_description": "synthetic"})
		return
	}
	// 登录码用过即废。
	g := s.codes[r.PostForm.Get("code")]
	g.used = true
	token := "token-" + rand.Text()
	s.tokens[token] = g.person
	write(w, map[string]any{"code": 0, "access_token": token, "expires_in": 7200, "token_type": "Bearer"})
}

// refusal 返回官方错误码，零表示可以换令牌。
func (s *Server) refusal(form url.Values) int {
	g := s.codes[form.Get("code")]
	verifier := form.Get("code_verifier")
	sum := sha256.Sum256([]byte(verifier))
	switch {
	case form.Get("grant_type") != "authorization_code" || form.Get("client_id") != AppID || form.Get("client_secret") != s.Secret:
		return 20002
	case g == nil:
		return 20003
	case g.used:
		return 20065
	case g.redirect != form.Get("redirect_uri"):
		return 20071
	// 没有登记摘要却带了原文，同样视为不符。
	case g.challenge == "" && verifier != "", g.challenge != "" && g.challenge != base64.RawURLEncoding.EncodeToString(sum[:]):
		return 20049
	}
	return 0
}

// person 按访问令牌返回本人信息。
func (s *Server) person(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var token string
	_, _ = fmt.Sscanf(r.Header.Get("Authorization"), "Bearer %s", &token)
	p, ok := s.tokens[token]
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		write(w, map[string]any{"code": 20005, "msg": "synthetic"})
		return
	}
	write(w, map[string]any{"code": 0, "msg": "success", "data": map[string]any{
		"open_id": p.OpenID, "union_id": "on_example", "tenant_key": p.TenantKey, "name": p.Name}})
}

// write 输出一段 JSON。
func write(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
