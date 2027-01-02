package testkit

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// WebSession 模拟本人在网页上的登录凭据，只能用在网页接口。
const WebSession = "web-session-fake"

// Seen 后端收到的一次请求。
type Seen struct {
	Path   string      // 方法、地址和参数
	Header http.Header // 请求头
	Body   string      // 正文
}

// Backend 按接口约定实现的模拟后端，数据全部虚构。
type Backend struct {
	*httptest.Server
	Hook func(w http.ResponseWriter, r *http.Request) bool // 插入异常返回，处理了就返回 true

	mu     sync.Mutex        // 保护下面各项
	seen   []Seen            // 收到过的请求
	logins map[string]*login // 进行中的登录，按取令牌用的凭据存放
	tokens map[string]*grant // 有效的令牌
	serial int               // 已经发出的编号
}

// login 一次短码登录。
type login struct {
	code  string    // 给本人核对的短码
	state string    // pending、approved、denied 或 used
	grant *grant    // 本人允许的范围
	until time.Time // 失效时间
}

// grant 一个令牌能做什么。
type grant struct {
	scopes []string  // 能读哪几项
	until  time.Time // 到期时间
}

// NewBackend 启动一个只听本机的模拟后端，测试结束自动关闭。
func NewBackend(t testing.TB) *Backend {
	t.Helper()
	b := &Backend{logins: map[string]*login{}, tokens: map[string]*grant{}}
	b.Server = httptest.NewServer(http.HandlerFunc(b.serve))
	t.Cleanup(b.Close)
	return b
}

// Seen 返回收到过的全部请求。
func (b *Backend) Seen() []Seen {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Seen(nil), b.seen...)
}

// Count 统计某个地址被请求了几次。
func (b *Backend) Count(part string) int {
	total := 0
	for _, s := range b.Seen() {
		if strings.Contains(s.Path, part) {
			total++
		}
	}
	return total
}

// Revoke 撤销全部令牌，相当于本人在网页点「撤销」。
func (b *Backend) Revoke() {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.tokens)
}

// Expire 让进行中的短码全部过期。
func (b *Backend) Expire() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, l := range b.logins {
		l.until = time.Now().Add(-time.Second)
	}
}

// Grant 直接发一个令牌，供只测查询的用例使用。
func (b *Backend) Grant(scopes ...string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.issue(&grant{scopes: scopes, until: time.Now().Add(30 * 24 * time.Hour)})
}

// issue 生成一个假令牌，调用前要先加锁。
func (b *Backend) issue(g *grant) string {
	b.serial++
	token := fmt.Sprintf("oshrm_pat_FAKEfakeFAKEfakeFAKEfakeFAKEfakeFAKE%05d", b.serial)
	b.tokens[token] = g
	return token
}

// Decide 模拟本人在网页上允许或拒绝，走约定里的网页接口。
func (b *Backend) Decide(t testing.TB, userCode, decision string, scopes ...string) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"userCode": userCode, "decision": decision, "scopes": scopes, "days": 30})
	r, _ := http.NewRequest(http.MethodPost, b.URL+"/admin/v1/agent-logins/decide", strings.NewReader(string(raw)))
	r.Header.Set("Authorization", "Bearer "+WebSession)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	// 网页上点不成说明用例本身写错了。
	if res.StatusCode != http.StatusOK {
		t.Fatalf("网页操作失败：%d", res.StatusCode)
	}
}

// serve 先记录，再按地址分派。
func (b *Backend) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seen = append(b.seen, Seen{Path: r.Method + " " + r.URL.RequestURI(), Header: r.Header.Clone(), Body: string(body)})
	// 用例要的异常返回优先。
	if b.Hook != nil && b.Hook(w, r) {
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "POST /agent/v1/login/start":
		b.start(w, body)
	case "POST /agent/v1/login/poll":
		b.poll(w, body)
	case "POST /admin/v1/agent-logins/decide":
		b.decide(w, r, body)
	default:
		b.read(w, r)
	}
}

// start 发起登录，返回短码和取令牌用的凭据。
func (b *Backend) start(w http.ResponseWriter, body []byte) {
	var in struct {
		DeviceName, Channel string // 电脑名字和来源
	}
	if json.Unmarshal(body, &in) != nil || in.DeviceName == "" {
		Refuse(w, 400, "VALIDATION", "缺少电脑名字")
		return
	}
	b.serial++
	device := fmt.Sprintf("oshrm_dev_FAKEfakeFAKEfakeFAKEfakeFAKEfakeFAKE%05d", b.serial)
	// 短码去掉容易看错的字母和数字。
	code := "BCDF-GHJ" + string("KLMNPQRSTVWXZ"[b.serial%13])
	b.logins[device] = &login{code: code, state: "pending", until: time.Now().Add(10 * time.Minute)}
	Answer(w, "ok", map[string]any{"deviceCode": device, "userCode": code,
		"verificationPath": "/agent-login?code=" + code, "expiresIn": 600, "interval": 5}, nil)
}

// poll 取回登录结果，令牌只给一次。
func (b *Backend) poll(w http.ResponseWriter, body []byte) {
	var in struct {
		DeviceCode string // 取令牌用的凭据
	}
	_ = json.Unmarshal(body, &in)
	l := b.logins[in.DeviceCode]
	switch {
	// 不存在、用过、过期说法相同，不让人试探。
	case l == nil || l.state == "used" || time.Now().After(l.until):
		Refuse(w, 401, "UNAUTHENTICATED", "这次登录已失效")
	case l.state == "pending":
		Answer(w, "pending_login", nil, nil)
	case l.state == "denied":
		Refuse(w, 403, "FORBIDDEN", "本人在网页上拒绝了这次登录")
	default:
		// 到这一步才生成令牌，允许以后不留明文。
		l.state = "used"
		data := tokenInfo(l.grant)
		data["token"] = b.issue(l.grant)
		Answer(w, "ok", data, nil)
	}
}

// decide 网页上的允许或拒绝，只认网页登录。
func (b *Backend) decide(w http.ResponseWriter, r *http.Request, body []byte) {
	var in struct {
		UserCode, Decision string   // 短码和决定
		Scopes             []string // 允许读哪几项
		Days               int      // 有效天数
	}
	if r.Header.Get("Authorization") != "Bearer "+WebSession || json.Unmarshal(body, &in) != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	for _, l := range b.logins {
		// 只处理还在等待的那一次。
		if l.code == in.UserCode && l.state == "pending" {
			l.state = map[string]string{"ALLOW": "approved", "DENY": "denied"}[in.Decision]
			l.grant = &grant{scopes: in.Scopes, until: time.Now().Add(time.Duration(in.Days) * 24 * time.Hour)}
			return
		}
	}
	w.WriteHeader(http.StatusNotFound)
}

// read 凭令牌读取，先查令牌，再查范围，最后取数。
func (b *Backend) read(w http.ResponseWriter, r *http.Request) {
	g := b.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	if g == nil || time.Now().After(g.until) {
		Refuse(w, 401, "UNAUTHENTICATED", "登录已失效")
		return
	}
	if r.URL.Path == "/agent/v1/token" {
		Answer(w, "ok", tokenInfo(g), nil)
		return
	}
	set, ok := sets[r.URL.Path]
	// 地址不在约定里。
	if !ok {
		Refuse(w, 404, "NOT_FOUND", "没有找到，或你没有权限查看")
		return
	}
	if !strings.Contains(strings.Join(g.scopes, " "), set.scope) {
		Refuse(w, 403, "FORBIDDEN", "没有查看这一项的权限")
		return
	}
	set.answer(w, r)
}

// tokenInfo 令牌自己的说明。
func tokenInfo(g *grant) map[string]any {
	return map[string]any{"deviceName": "模拟电脑", "scopes": g.scopes, "book": "模拟账套", "expiresAt": g.until.Format(time.RFC3339)}
}

// answer 不翻页的直接返回，翻页的先核对参数再切出一页。
func (s dataset) answer(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if s.one != nil {
		Answer(w, "ok", s.one, nil)
		return
	}
	page, bad1 := strconv.Atoi(q.Get("page"))
	size, bad2 := strconv.Atoi(q.Get("pageSize"))
	// 参数不对时明确拒绝，不悄悄改成默认值。
	if bad1 != nil || bad2 != nil || page < 1 || size < 1 || size > 100 || len(q) != 2 {
		Refuse(w, 400, "VALIDATION", "页数不对")
		return
	}
	first := min((page-1)*size, len(s.rows))
	last := min(first+size, len(s.rows))
	Answer(w, "ok", s.rows[first:last], map[string]any{"page": page, "pageSize": size, "total": len(s.rows), "hasMore": last < len(s.rows)})
}

// Answer 写出成功的返回。
func Answer(w http.ResponseWriter, status string, data any, meta map[string]any) {
	out := map[string]any{"requestId": "req-0001", "asOf": "2027-01-01T09:30:00+08:00", "notice": "服务器写的提醒"}
	// 有翻页信息时并进来。
	for k, v := range meta {
		out[k] = v
	}
	write(w, 200, map[string]any{"ok": true, "status": status, "data": data, "meta": out})
}

// Refuse 写出失败的返回。
func Refuse(w http.ResponseWriter, status int, code, message string) {
	write(w, status, map[string]any{"ok": false, "status": "error",
		"error": map[string]any{"code": code, "message": message, "hint": "请联系系统管理员", "requestId": "req-0002"}})
}

// write 写出 JSON。
func write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
