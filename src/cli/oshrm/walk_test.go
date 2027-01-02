//go:build unix

// 走查：把程序真正编译出来，对着模拟后端完整走一遍命令行和 MCP。
package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"oshrm/internal/reply"
	"oshrm/internal/testkit"
)

// walker 编译好的程序和它的运行环境。
type walker struct {
	t    *testing.T // 当前测试
	bin  string     // 程序位置
	home string     // 临时的家目录
}

// build 编译程序，并把系统钥匙串换成假工具，不碰这台电脑真正的钥匙串。
func build(t *testing.T, tool string) walker {
	t.Helper()
	w := walker{t: t, bin: filepath.Join(t.TempDir(), "oshrm"), home: t.TempDir()}
	flags := "-X oshrm/internal/vault.macTool=" + tool + " -X oshrm/internal/vault.linuxTool=" + tool
	out, err := exec.Command("go", "build", "-trimpath", "-ldflags", flags, "-o", w.bin, ".").CombinedOutput()
	if err != nil {
		t.Fatalf("编译失败：%s", out)
	}
	return w
}

// run 运行一次，返回退出码和输出，并记下这一步的实际结果。
func (w walker) run(input string, args ...string) (int, string) {
	w.t.Helper()
	cmd := exec.Command(w.bin, args...)
	cmd.Env = []string{"HOME=" + w.home, "PATH=/usr/bin:/bin", "DBUS_SESSION_BUS_ADDRESS=fake"}
	cmd.Stdin = strings.NewReader(input)
	raw, _ := cmd.CombinedOutput()
	code, out := cmd.ProcessState.ExitCode(), string(raw)
	// 标准输出和标准错误都不能有令牌。
	if strings.Contains(out, "FAKEfake") {
		w.t.Errorf("%v 的输出里有令牌", args)
	}
	shown := []rune(strings.TrimSpace(out))
	w.t.Logf("oshrm %s → %d  %s", strings.Join(args, " "), code, string(shown[:min(len(shown), 230)]))
	return code, out
}

// step 运行一次并核对退出码和输出里的一段文字。
func (w walker) step(line string, want int, part string) string {
	w.t.Helper()
	code, out := w.run("", strings.Fields(line)...)
	if code != want || !strings.Contains(out, part) {
		w.t.Errorf("oshrm %s 应为 %d 并含有 %s", line, want, part)
	}
	return out
}

// signIn 分步登录，并由模拟的本人在网页上允许。
func (w walker) signIn(web *testkit.Backend, server string) {
	w.t.Helper()
	out := w.step("login"+server+" --no-wait", 10, `"status":"pending_login"`)
	w.step("login --complete", 10, `"status":"pending_login"`)
	var d reply.Document
	if json.Unmarshal([]byte(out), &d) != nil || d.Login == nil {
		w.t.Fatal("没有短码")
	}
	web.Decide(w.t, d.Login.UserCode, "ALLOW", "profile:self", "todo:self", "org:read", "position:read")
	w.step("login --complete", 0, `"canRead":["本人资料","本人待办","组织","岗位"]`)
}

// queries 四项查询各一次。
func (w walker) queries(want int, parts ...string) {
	w.t.Helper()
	for i, line := range []string{"me", "todo list", "org list", "position list --page 3 --page-size 20"} {
		w.step(line, want, parts[i%len(parts)])
	}
}

// TestWalk 用钥匙串保存：登录、四项查询、MCP、撤销后再查、退出登录。
func TestWalk(t *testing.T) {
	tool := testkit.FakeTool(t, map[bool]string{true: "darwin", false: "linux"}[isMac()])
	web := testkit.NewBackend(t)
	w := build(t, tool)
	w.step("status", 3, "--server")
	w.signIn(web, " --server "+web.URL)
	w.step("status", 0, `"daysLeft":29`)
	w.queries(0, "模拟员工己", testkit.Injection, "模拟集团", `"total":45,"hasMore":false`)
	w.talk(`"isError":false`)
	// 本人在网页上撤销以后，四项都查不了，MCP 也一样。
	web.Revoke()
	w.queries(3, "UNAUTHENTICATED")
	w.talk(`"isError":true`)
	w.step("logout", 0, `"removed":true`)
	w.step("me", 3, "还没有登录")
	w.clean(tool)
}

// clean 令牌只从标准输入交给钥匙串工具，参数里没有，家目录里也没有留下文件。
func (w walker) clean(tool string) {
	w.t.Helper()
	args := strings.Fields(testkit.Beside(tool, "args"))
	for _, one := range args {
		// 固定的参数都很短，换过写法的令牌有上百个字。
		if len(one) > 40 {
			w.t.Errorf("参数里有秘密：%d 个字", len(one))
		}
	}
	if len(args) == 0 {
		w.t.Error("没有用到钥匙串工具")
	}
	if left, _ := filepath.Glob(filepath.Join(w.home, ".config", "*")); len(left) != 0 {
		w.t.Errorf("有钥匙串时不应留下文件：%v", left)
	}
}

// isMac 判断假工具该模仿哪个系统。
func isMac() bool {
	_, err := os.Stat("/System/Library")
	return err == nil
}

// talk 用 MCP 握手、列工具、调用，核对回答。
func (w walker) talk(part string) {
	w.t.Helper()
	lines := []string{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"走查","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"oshrm_todo_list","arguments":{"page":1}}}`}
	code, out := w.run(strings.Join(lines, "\n")+"\n", "mcp")
	for _, want := range []string{`"protocolVersion":"2025-11-25"`, `"name":"oshrm_position_list"`, part} {
		if code != 0 || !strings.Contains(out, want) {
			w.t.Errorf("MCP 应为 0 并含有 %s：%d %s", want, code, out)
		}
	}
	w.t.Logf("MCP 的最后一条回答：%.400s", out[strings.LastIndex(out, `{"jsonrpc"`):])
}

// TestWalkFile 没有钥匙串时存成文件：只有本人能读，放宽权限就拒绝，退出登录以后能重新来。
func TestWalkFile(t *testing.T) {
	web := testkit.NewBackend(t)
	w := build(t, "/nonexistent/tool")
	w.signIn(web, " --server "+web.URL)
	// 文件要在约定的位置，并且只有本人能读写。
	file := filepath.Join(w.home, ".config", "oshrm", "credentials.json")
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("文件权限不对：%v %v", info, err)
	}
	w.queries(0, `"ok":true`)
	// 模拟有人把权限放宽。
	if err = os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	before := len(web.Seen())
	if w.step("me", 1, "可能被别人读到"); len(web.Seen()) != before {
		t.Error("权限不对时不应发请求")
	}
	w.step("logout", 0, `"removed":true`)
	w.step("status", 3, "还没有登录")
}
