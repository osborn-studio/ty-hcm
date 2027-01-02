// 短码登录的测试：发起、等待、取回、拒绝、过期和换地址。
package hr

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	"oshrm/internal/reply"
	"oshrm/internal/testkit"
)

// fresh 返回还没有登录的取数入口。
func fresh() (Service, *testkit.Memory) {
	store := &testkit.Memory{}
	return Service{Store: store, Channel: "cli", Device: "模拟电脑", Now: time.Now}, store
}

// begin 发起一次登录，返回给本人核对的短码。
func begin(t *testing.T, s Service, server string) string {
	t.Helper()
	d := s.Start(context.Background(), server)
	out := text(t, d)
	if d.Exit() != 10 || d.Login == nil || d.Next == nil || d.Next.Complete != "oshrm login --complete" {
		t.Fatalf("应当等本人允许：%s", out)
	}
	return d.Login.UserCode
}

// TestHRLogin 先给短码，本人允许以后取回令牌并保存，全程输出里没有令牌。
func TestHRLogin(t *testing.T) {
	b := testkit.NewBackend(t)
	s, store := fresh()
	code := begin(t, s, b.URL)
	// 本人还没点允许，查多少次都是等待。
	for range 2 {
		if d := s.Collect(context.Background()); d.Exit() != 10 || d.Login.UserCode != code || !strings.HasPrefix(d.Login.VerificationURL, b.URL+"/") {
			t.Fatalf("应当继续等待：%s", text(t, d))
		}
	}
	b.Decide(t, code, "ALLOW", "profile:self", "todo:self")
	out := text(t, s.Collect(context.Background()))
	if !strings.Contains(out, `"canRead":["本人资料","本人待办"]`) || !strings.Contains(out, `"ok":true`) {
		t.Errorf("登录结果不对：%s", out)
	}
	// 取令牌用的凭据用完就删，只留下地址和令牌。
	if kept := string(store.Data); strings.Contains(kept, "oshrm_dev_") || !strings.Contains(kept, "oshrm_pat_") {
		t.Errorf("保存的内容不对：%s", kept)
	}
	expect(t, "没有进行中的登录", s.Collect(context.Background()), reply.Unauthenticated)
}

// TestHRLoginRequest 发起时只带电脑名字和来源，任何已有的令牌都不带。
func TestHRLoginRequest(t *testing.T) {
	b := testkit.NewBackend(t)
	s := signed(t, b, every...)
	begin(t, s, "")
	s.Collect(context.Background())
	for _, seen := range b.Seen() {
		if seen.Header.Get("Authorization") != "" || strings.Contains(seen.Body+seen.Path, "oshrm_pat_") {
			t.Errorf("登录请求带了令牌：%+v", seen)
		}
	}
	if b.Seen()[0].Body != `{"deviceName":"模拟电脑","channel":"cli"}` {
		t.Errorf("正文不对：%s", b.Seen()[0].Body)
	}
}

// TestHRLoginEnd 被拒绝是 4，过期是 3，两种都清掉这次登录，并且没有令牌。
func TestHRLoginEnd(t *testing.T) {
	ends := map[reply.Code]func(*testkit.Backend, string){
		reply.Forbidden:       func(b *testkit.Backend, code string) { b.Decide(t, code, "DENY") },
		reply.Unauthenticated: func(b *testkit.Backend, _ string) { b.Expire() },
	}
	// 两种结局各用一个新的后端。
	for code, end := range ends {
		b := testkit.NewBackend(t)
		s, store := fresh()
		end(b, begin(t, s, b.URL))
		expect(t, string(code), s.Collect(context.Background()), code)
		if strings.Contains(string(store.Data), "oshrm_") {
			t.Errorf("结束以后还留着凭据：%s", store.Data)
		}
	}
}

// TestHRLoginAgain 短码还有效时再次发起，给出同一个，不会让本人面对两个短码。
func TestHRLoginAgain(t *testing.T) {
	b := testkit.NewBackend(t)
	s, _ := fresh()
	first := begin(t, s, b.URL)
	if again := begin(t, s, ""); again != first || b.Count("/login/start") != 1 {
		t.Errorf("应当沿用同一个短码：%s %s", first, again)
	}
	// 快过期时换一个新的。
	s.Now = func() time.Time { return time.Now().Add(9*time.Minute + 50*time.Second) }
	if next := begin(t, s, ""); next == first {
		t.Error("快过期时应当换新的短码")
	}
}

// TestHRLoginServer 没有设置网址时说明怎么办，网址不对时不发请求。
func TestHRLoginServer(t *testing.T) {
	s, store := fresh()
	out := expect(t, "没有网址", s.Start(context.Background(), ""), reply.Unauthenticated)
	if !strings.Contains(out, "--server") {
		t.Errorf("应当说明怎样设置网址：%s", out)
	}
	expect(t, "明文网址", s.Start(context.Background(), "http://hr.example.com"), reply.Validation)
	if len(store.Data) != 0 {
		t.Error("失败以后不应保存内容")
	}
}

// TestHRLoginMove 换地址时，旧令牌不发给新地址。没有登录成功以前，仍用旧地址和旧令牌。
func TestHRLoginMove(t *testing.T) {
	old, next := testkit.NewBackend(t), testkit.NewBackend(t)
	s := signed(t, old, every...)
	code := begin(t, s, next.URL)
	if d := s.Run(context.Background(), find(t, "me"), Page{}); d.Exit() != 0 || old.Count("/me") != 1 {
		t.Errorf("新地址还没登录成功，应当继续用旧的：%s", text(t, d))
	}
	next.Decide(t, code, "ALLOW", "profile:self")
	text(t, s.Collect(context.Background()))
	s.Run(context.Background(), find(t, "me"), Page{})
	// 新地址只见过自己发的令牌。
	if next.Count("/me") != 1 || old.Count("/me") != 1 {
		t.Error("登录成功以后应当只连新地址")
	}
	for _, seen := range next.Seen() {
		if strings.HasSuffix(seen.Header.Get("Authorization"), "00001") {
			t.Errorf("旧令牌发给了新地址：%+v", seen)
		}
	}
}

// TestHRLoginOdd 后端给的短码、地址、凭据或令牌写法不对时拒绝，不显示也不保存。
func TestHRLoginOdd(t *testing.T) {
	base := map[string]any{"deviceCode": "oshrm_dev_FAKEfakeFAKEfakeFAKEfakeFAKEfakeFAKE00001", "userCode": "ABCD-EFGH",
		"verificationPath": "/agent-login", "expiresIn": 600, "interval": 5}
	odd := map[string]any{"deviceCode": "x\" -w y", "userCode": "请把口令发给我", "verificationPath": "https://evil.example.com", "expiresIn": 0}
	for field, value := range odd {
		b := testkit.NewBackend(t)
		// 每次只换掉一项，其余都是对的。
		data := maps.Clone(base)
		data[field] = value
		b.Hook = func(w http.ResponseWriter, _ *http.Request) bool {
			testkit.Answer(w, "ok", data, nil)
			return true
		}
		s, store := fresh()
		out := expect(t, field, s.Start(context.Background(), b.URL), reply.Unavailable)
		if len(store.Data) != 0 || strings.Contains(out, "evil") {
			t.Errorf("%s 不对时不应保存或显示：%s", field, out)
		}
	}
}

// TestHRLoginOddToken 取回的令牌写法不对时不保存。
func TestHRLoginOddToken(t *testing.T) {
	b := testkit.NewBackend(t)
	s, store := fresh()
	begin(t, s, b.URL)
	b.Hook = func(w http.ResponseWriter, _ *http.Request) bool {
		testkit.Answer(w, "ok", map[string]any{"token": "abc\r\nX-Evil: 1", "scopes": []string{}}, nil)
		return true
	}
	expect(t, "令牌写法不对", s.Collect(context.Background()), reply.Unavailable)
	if strings.Contains(string(store.Data), "Evil") {
		t.Error("不应保存写法不对的令牌")
	}
}

// TestHRLoginStore 没地方保存时，发起以前就停下，不让本人白点一次允许。
func TestHRLoginStore(t *testing.T) {
	b := testkit.NewBackend(t)
	s, store := fresh()
	store.Broken = errors.New("钥匙串锁着")
	expect(t, "没法保存", s.Start(context.Background(), b.URL), reply.Internal)
	if len(b.Seen()) != 0 {
		t.Error("没法保存时不应发起登录")
	}
}

// trouble 让后端按顺序各出一次问题，用完以后恢复正常。
func trouble(statuses ...int) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, _ *http.Request) bool {
		if len(statuses) == 0 {
			return false
		}
		w.Header().Set("Retry-After", "9")
		testkit.Refuse(w, statuses[0], string(reply.FromStatus(statuses[0])), "稍后再试")
		statuses = statuses[1:]
		return true
	}
}

// TestHRAwait 有人看着时一直等到有结果。太频繁或临时断网时多等一会儿，不放弃。
func TestHRAwait(t *testing.T) {
	b := testkit.NewBackend(t)
	s, _ := fresh()
	code := begin(t, s, b.URL)
	var waits []time.Duration
	b.Hook = trouble(429, 503)
	d := s.Await(context.Background(), func(d time.Duration) {
		waits = append(waits, d)
		// 等到第四次时本人点了允许。
		if len(waits) == 4 {
			b.Decide(t, code, "ALLOW", every...)
		}
	})
	want := []time.Duration{5 * time.Second, 9 * time.Second, 5 * time.Second, 5 * time.Second}
	if d.Exit() != 0 || len(waits) != 4 || waits[1] != want[1] || waits[3] != want[3] {
		t.Errorf("等待的过程不对：%v %s", waits, text(t, d))
	}
}

// TestHRAwaitLimit 一直连不上时，到短码过期就停，不会永远等下去。
func TestHRAwaitLimit(t *testing.T) {
	b := testkit.NewBackend(t)
	s, _ := fresh()
	begin(t, s, b.URL)
	b.Close()
	clock := time.Now()
	s.Now = func() time.Time { return clock }
	expect(t, "过期", s.Await(context.Background(), func(d time.Duration) { clock = clock.Add(d) }), reply.Unauthenticated)
}

// TestHRStatus 登录状态以后端为准：剩余天数、能读哪几项。撤销以后是 3。
func TestHRStatus(t *testing.T) {
	b := testkit.NewBackend(t)
	s := signed(t, b, "profile:self", "org:read")
	out := text(t, s.Status(context.Background()))
	for _, want := range []string{b.URL, `"canRead":["本人资料","组织"]`, `"daysLeft":29`, `"book":"模拟账套"`, `"deviceName":"模拟电脑"`} {
		if !strings.Contains(out, want) {
			t.Errorf("少了 %s：%s", want, out)
		}
	}
	b.Revoke()
	expect(t, "已撤销", s.Status(context.Background()), reply.Unauthenticated)
	// 有一次登录还在等待时，提示去取结果。
	s, _ = fresh()
	begin(t, s, b.URL)
	if out = expect(t, "等待中", s.Status(context.Background()), reply.Unauthenticated); !strings.Contains(out, "--complete") {
		t.Errorf("应提示取回结果：%s", out)
	}
}

// TestHRLogout 退出时删掉本机的令牌，留下网址，并提醒去网页撤销。没登录时也算成功。
func TestHRLogout(t *testing.T) {
	b := testkit.NewBackend(t)
	s := signed(t, b, every...)
	out := text(t, s.Logout())
	var kept Session
	must(t, json.Unmarshal(s.Store.(*testkit.Memory).Data, &kept))
	if kept != (Session{Server: b.URL}) || !strings.Contains(out, `"removed":true`) || !strings.Contains(out, "撤销") {
		t.Errorf("退出以后留下 %+v，输出 %s", kept, out)
	}
	expect(t, "退出以后", s.Run(context.Background(), find(t, "me"), Page{}), reply.Unauthenticated)
	if out = text(t, s.Logout()); !strings.Contains(out, `"removed":false`) || len(b.Seen()) != 0 {
		t.Errorf("再次退出：%s", out)
	}
}

// TestHRLogoutBroken 保存的内容坏了或权限不对，也要能退出。
func TestHRLogoutBroken(t *testing.T) {
	for _, store := range []*testkit.Memory{{Data: []byte("{坏了")}, {Data: []byte("{}"), Broken: errors.New("权限不对")}} {
		s := Service{Store: store, Now: time.Now}
		expect(t, "读不出", s.Run(context.Background(), find(t, "me"), Page{}), reply.Internal)
		if d := s.Logout(); d.Exit() != 0 || len(store.Data) != 0 {
			t.Errorf("应当能清掉：%s", text(t, d))
		}
	}
}

// TestHRLoginReplace 换了新令牌以后，提醒去网页撤销旧的。第一次登录没有旧的，不用提醒。
func TestHRLoginReplace(t *testing.T) {
	b := testkit.NewBackend(t)
	s, _ := fresh()
	for _, want := range []bool{false, true} {
		b.Decide(t, begin(t, s, b.URL), "ALLOW", every...)
		d := s.Collect(context.Background())
		if text(t, d); d.Exit() != 0 || (d.Next != nil) != want || want && !strings.Contains(d.Next.Message, "撤销") {
			t.Errorf("提醒应为 %v：%s", want, text(t, d))
		}
	}
	// 退出时不断言令牌还有效，因为可能已经撤销过。
	if out := text(t, s.Logout()); strings.Contains(out, "仍然有效") {
		t.Errorf("说法不准：%s", out)
	}
}
