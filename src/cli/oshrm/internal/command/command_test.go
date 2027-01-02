// 命令行的测试：输出永远是一份 JSON、退出码、分步登录、没有令牌选项、没有人看着时不等待。
package command

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"oshrm/internal/reply" // 统一的错误码
	"oshrm/internal/testkit"
	"oshrm/internal/vault"
)

// bench 一次测试用的环境。
type bench struct {
	t     *testing.T          // 当前测试
	store *testkit.Memory     // 登录信息
	seen  bool                // 有没有人在终端前
	sleep func(time.Duration) // 等待时做什么
}

// run 运行一次，返回退出码、标准输出和标准错误。输出必须正好是一份 JSON。
func (b bench) run(args ...string) (int, string, string) {
	b.t.Helper()
	var out, err bytes.Buffer
	p := Program{In: strings.NewReader(""), Out: &out, Err: &err, Attended: b.seen, Sleep: b.sleep, Device: "模拟电脑", Now: time.Now,
		Open: func() (vault.Store, error) { return b.store, nil }}
	code := p.Run(context.Background(), args)
	dec := json.NewDecoder(bytes.NewReader(out.Bytes()))
	var one struct {
		OK *bool // 是否成功
	}
	// 读完一份以后应当正好结束。
	if dec.Decode(&one) != nil || one.OK == nil || dec.Decode(&one) != io.EOF {
		b.t.Errorf("%v 的输出不是一份 JSON：%q", args, out.String())
	}
	if *one.OK != (code == 0 || code == 10) {
		b.t.Errorf("%v 的退出码 %d 和内容对不上：%s", args, code, out.String())
	}
	if strings.Contains(out.String()+err.String(), "FAKEfake") {
		b.t.Errorf("%v 的输出里有令牌：%s%s", args, out.String(), err.String())
	}
	return code, out.String(), err.String()
}

// newBench 建立没有登录、也没有人看着的环境。
func newBench(t *testing.T) bench {
	return bench{t: t, store: &testkit.Memory{}, sleep: func(time.Duration) { t.Error("没有人看着时不应等待") }}
}

// userCode 从输出里取出短码。
func userCode(t *testing.T, out string) string {
	t.Helper()
	var d reply.Document
	if json.Unmarshal([]byte(out), &d) != nil || d.Login == nil {
		t.Fatalf("没有短码：%s", out)
	}
	return d.Login.UserCode
}

// TestCommandSteps 分步登录，再查四项，撤销后是 3，最后退出。
func TestCommandSteps(t *testing.T) {
	b, web := newBench(t), testkit.NewBackend(t)
	code, out, _ := b.run("login", "--server", web.URL, "--no-wait")
	if code != 10 || !strings.Contains(out, `"complete":"oshrm login --complete"`) {
		t.Fatalf("应当先给短码：%d %s", code, out)
	}
	if code, _, _ = b.run("login", "--complete"); code != 10 {
		t.Errorf("本人还没点时应为 10，得到 %d", code)
	}
	web.Decide(t, userCode(t, out), "ALLOW", "profile:self", "todo:self", "org:read", "position:read")
	out = b.each(0, "login --complete", "status", "me", "todo list", "org list --page 1 --page-size 2", "position list --page=2")
	if !strings.Contains(out, `"page":2,"pageSize":20,"total":45,"hasMore":true`) {
		t.Errorf("翻页不对：%s", out)
	}
	// 撤销以后查不了，但能退出。
	web.Revoke()
	b.each(3, "me", "status")
	b.each(0, "logout")
}

// each 依次运行几条命令，退出码都要相同，返回最后一条的输出。
func (b bench) each(want int, lines ...string) string {
	b.t.Helper()
	last := ""
	for _, line := range lines {
		code, out, _ := b.run(strings.Fields(line)...)
		if code != want {
			b.t.Errorf("%s 应为 %d，得到 %d %s", line, want, code, out)
		}
		last = out
	}
	return last
}

// TestCommandUnattended 没有人看着时，不带 --no-wait 也马上返回，不会卡住。
func TestCommandUnattended(t *testing.T) {
	web := testkit.NewBackend(t)
	code, out, err := newBench(t).run("login", "--server", web.URL)
	if code != 10 || userCode(t, out) == "" || err != "" || web.Count("/login/poll") != 0 {
		t.Errorf("应当马上返回：%d %s %s", code, out, err)
	}
}

// TestCommandAttended 有人看着时，网址和短码写到标准错误，一直等到允许，标准输出仍是一份 JSON。
func TestCommandAttended(t *testing.T) {
	b, web := newBench(t), testkit.NewBackend(t)
	b.seen = true
	b.sleep = func(time.Duration) { web.Decide(t, "BCDF-GHJL", "ALLOW", "profile:self") }
	code, out, err := b.run("login", "--server", web.URL)
	if code != 0 || !strings.Contains(err, "BCDF-GHJL") || !strings.Contains(err, web.URL) || !strings.Contains(err, "自己刚刚发起") {
		t.Errorf("得到 %d %s %s", code, out, err)
	}
	// 给人看时分行缩进。
	if !strings.Contains(out, "\n  \"ok\": true") {
		t.Errorf("应当分行：%s", out)
	}
	// 有人看着也可以要求不等待。
	b.sleep = func(time.Duration) { t.Error("写了 --no-wait 就不应等待") }
	if code, _, _ = b.run("login", "--no-wait"); code != 10 {
		t.Errorf("应为 10，得到 %d", code)
	}
}

// TestCommandBadArgs 写法不对一律是 2，不发请求，也不重复用户写的内容，里面可能有口令。
func TestCommandBadArgs(t *testing.T) {
	web := testkit.NewBackend(t)
	for _, line := range []string{"", "secretword", "me secretword", "me --page 1", "todo", "todo approve", "todo list --page 0", "org list --page secretword",
		"org list --page", "org list --page-size 101", "org list --user secretword", "position list --page 1 --page 2", "login --token secretword", "login --token=secretword",
		"--token secretword me", "login --no-wait --complete", "login --server http://hr.example.com", "login --server", "status --page 1", "logout now", "mcp --port 80", "login --complete --server https://hr.example.com"} {
		b := newBench(t)
		code, out, err := b.run(strings.Fields(line)...)
		if code != 2 || strings.Contains(out+err, "secretword") || len(b.store.Data) != 0 || len(web.Seen()) != 0 {
			t.Errorf("%q 得到 %d %s %s", line, code, out, err)
		}
	}
	// 想直接给令牌的，说明为什么不行。
	if _, out, _ := newBench(t).run("login", "--token", "secretword"); !strings.Contains(out, "不接受令牌") {
		t.Errorf("应当说明不接受令牌：%s", out)
	}
}

// TestCommandHelp 说明和版本也是一份 JSON，不需要登录，列出全部命令和退出码。
func TestCommandHelp(t *testing.T) {
	for _, line := range []string{"help", "--help", "-h", "me --help", "org list -h"} {
		code, out, _ := newBench(t).run(strings.Fields(line)...)
		for _, want := range []string{"login", "logout", "status", "me", "todo list", "org list", "position list", "mcp", `"10"`, "--page-size"} {
			if code != 0 || !strings.Contains(out, want) {
				t.Errorf("%s 少了 %s：%s", line, want, out)
			}
		}
	}
	if code, out, _ := newBench(t).run("--version"); code != 0 || !strings.Contains(out, `"version":"`) {
		t.Errorf("版本不对：%s", out)
	}
}

// TestCommandNoStore 没有地方保存时，查询报错，说明照样能看。
func TestCommandNoStore(t *testing.T) {
	var out bytes.Buffer
	p := Program{Out: &out, Err: io.Discard, Now: time.Now, Open: func() (vault.Store, error) {
		return nil, reply.NewFault(reply.Internal, "找不到家目录", "换个终端")
	}}
	if code := p.Run(context.Background(), []string{"me"}); code != 1 || !strings.Contains(out.String(), "找不到家目录") {
		t.Errorf("得到 %d %s", code, out.String())
	}
	if code := p.Run(context.Background(), []string{"help"}); code != 0 {
		t.Errorf("说明应当照样能看，得到 %d", code)
	}
}

// TestCommandMCP mcp 命令用标准输入输出说协议，来源写成 mcp。
func TestCommandMCP(t *testing.T) {
	web := testkit.NewBackend(t)
	store := &testkit.Memory{Data: []byte(`{"server":"` + web.URL + `","token":"` + web.Grant("profile:self") + `"}`)}
	var out bytes.Buffer
	in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"oshrm_me_get"}}` + "\n"
	p := Program{In: strings.NewReader(in), Out: &out, Err: io.Discard, Now: time.Now, Open: func() (vault.Store, error) { return store, nil }}
	if code := p.Run(context.Background(), []string{"mcp"}); code != 0 || strings.Count(out.String(), "\n") != 2 || !strings.Contains(out.String(), "模拟员工己") {
		t.Errorf("得到 %d %s", code, out.String())
	}
	if web.Seen()[0].Header.Get("X-Oshrm-Channel") != "mcp" {
		t.Error("来源应当写成 mcp")
	}
}

// TestCommandTerminal 空设备、普通文件和管道都不算有人看着。
func TestCommandTerminal(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	// 三种都不能当成终端，否则没有人看着时会一直等。
	for _, f := range []*os.File{null, r, w} {
		if Terminal(f) {
			t.Errorf("%s 不是终端", f.Name())
		}
	}
}

// TestCommandDevice 电脑名字去掉多余的后缀和控制字符，最多 64 个字，没有名字时给一个说法。
func TestCommandDevice(t *testing.T) {
	cases := map[string]string{"desk.local": "desk", "前台\x1b电脑": "前台电脑", "": "未命名的电脑", ".local": "未命名的电脑",
		strings.Repeat("长", 90): strings.Repeat("长", 64)}
	for in, want := range cases {
		if got := DeviceName(in); got != want {
			t.Errorf("%q 得到 %q，应为 %q", in, got, want)
		}
	}
}
