// 走查：空库按完整流程装好，启动真实后端，用编译出的命令行走完个人令牌的一生。全部是虚构数据，只听本机。
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/provision"
)

// walk 一次走查用到的程序、地址和网页登录。
type walk struct {
	t      *testing.T // 当前测试
	server string     // 后端程序
	cli    string     // 命令行程序
	home   string     // 命令行的临时家目录
	addr   string     // 后端地址，只在本机
	key    string     // 口令传输密钥
	login  string     // 管理员的登录内容
	token  string     // 管理员的网页登录凭据
	log    *os.File   // 后端的全部输出
	halt   func()     // 停下正在运行的后端
}

// TestDatabaseAgentWalk 装库、开通、启动、登录、撤销。开关不填时关闭，重启以后令牌照常有效。
func TestDatabaseAgentWalk(t *testing.T) {
	w := newWalk(t, installed(t))
	w.start("")
	w.step(9, "UNAVAILABLE", "login", "--server", "http://"+w.addr, "--no-wait")
	w.start("1")
	w.signIn()
	w.start("1")
	w.step(0, `"canRead":["本人资料","本人待办","组织","岗位"]`, "status")
	token := w.saved()
	id := w.web("agent-tokens/list", map[string]any{})["items"].([]any)[0].(map[string]any)["id"]
	w.web("agent-tokens/revoke", map[string]any{"id": id, "requestKey": "stop"})
	w.step(3, "UNAUTHENTICATED", "status")
	w.halt()
	// 后端的输出里没有令牌。
	require.Contains(t, w.logs(), "AGENT_USE token=")
	require.NotContains(t, w.logs(), token)
}

// installed 空库按两份许可装完并开通，返回管理员的口令。
func installed(t *testing.T) string {
	t.Helper()
	s := newSite(t)
	s.register(t, s.database(t))
	rehearsed, err := s.run(t, "rehearse")
	require.NoError(t, err)
	for range 2 {
		s.permit(t, rehearsed)
		_, err = s.prepare(t)
		require.NoError(t, err)
	}
	return opened(t)
}

// opened 用正式的开通流程建一家虚构企业，返回管理员的口令。
func opened(t *testing.T) string {
	t.Helper()
	db, err := localdb.Open(t.Context(), os.Getenv("PLAT_DSN"))
	require.NoError(t, err)
	defer db.Close()
	now := time.Now().UTC()
	in := provision.Input{CustomerKey: "walk", Name: "模拟企业", Kind: "SINGLE", TimeZone: "Asia/Shanghai", BookCode: "first", BookName: "模拟账套",
		Username: "walk_admin", AdminName: "模拟管理员", PersonKey: "walk-admin", Password: rand.Text(), From: now.Add(-time.Hour), Until: now.Add(24 * time.Hour),
		RequestKey: rand.Text(), Operator: "tester", Evidence: "walk-approval"}
	_, err = provision.Apply(t.Context(), db.Client, in)
	require.NoError(t, err)
	return in.Password
}

// newWalk 编译两个程序。命令行的系统钥匙串换成不存在的工具，登录信息只会写进临时家目录。
func newWalk(t *testing.T, password string) *walk {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	out := t.TempDir()
	w := &walk{t: t, server: filepath.Join(out, "admin-server"), cli: filepath.Join(out, "oshrm"), home: t.TempDir(), addr: l.Addr().String(), key: rand.Text()[:16]}
	require.NoError(t, l.Close())
	w.log, err = os.Create(filepath.Join(out, "server.log"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = w.log.Close() })
	w.build("../server", w.server)
	// 钥匙串工具换成不存在的路径，只能退回到临时目录里的文件。
	const tool = "/nonexistent/tool"
	w.build("../../../../../../cli/oshrm", w.cli, "-ldflags", "-X oshrm/internal/vault.macTool="+tool+" -X oshrm/internal/vault.linuxTool="+tool)
	w.login = w.sealed(password)
	return w
}

// sealed 管理员的登录内容，口令按网页的写法加密。
func (w *walk) sealed(password string) string {
	w.t.Helper()
	raw, err := crypto.AesEncrypt([]byte(password), []byte(w.key), []byte(w.key))
	require.NoError(w.t, err)
	body, err := json.Marshal(map[string]any{"username": "walk_admin", "password": base64.StdEncoding.EncodeToString(raw), "grant_type": "password"})
	require.NoError(w.t, err)
	return string(body)
}

// logs 后端到现在为止的全部输出。
func (w *walk) logs() string {
	w.t.Helper()
	raw, err := os.ReadFile(w.log.Name())
	require.NoError(w.t, err)
	return string(raw)
}

// build 在指定目录编译一个程序。
func (w *walk) build(dir, out string, flags ...string) {
	w.t.Helper()
	cmd := exec.Command("go", append(append([]string{"build"}, flags...), "-o", out, ".")...)
	cmd.Dir = dir
	text, err := cmd.CombinedOutput()
	require.NoError(w.t, err, string(text))
}

// start 用指定的开关值重新启动后端，等就绪检查通过，再登录网页。
func (w *walk) start(agent string) {
	w.t.Helper()
	if w.halt != nil {
		w.halt()
	}
	cmd := exec.Command(w.server)
	// 不继承本机环境，只给部署时要填的几项。
	cmd.Env = []string{"PLAT_DSN=" + os.Getenv("PLAT_DSN"), "PLAT_DB_TARGET=" + os.Getenv("PLAT_DB_TARGET"), "PLAT_DB_MARK=" + os.Getenv("PLAT_DB_MARK"),
		"PLAT_WORKSPACE=1", "PLAT_BOOKS=1", "PLAT_LISTEN_ADDR=" + w.addr, "VITE_AES_KEY=" + w.key, "PLAT_AGENT_ACCESS=" + agent}
	cmd.Stdout, cmd.Stderr = w.log, w.log
	require.NoError(w.t, cmd.Start())
	// 只停这里启动的进程，失败提前退出时也会停。
	w.halt = sync.OnceFunc(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	w.t.Cleanup(w.halt)
	require.Eventually(w.t, w.ready, 30*time.Second, 100*time.Millisecond, "后端没有就绪")
	w.token, _ = w.web("login", json.RawMessage(w.login))["access_token"].(string)
}

// ready 部署时用的同一个就绪检查。
func (w *walk) ready() bool {
	got, err := http.Get("http://" + w.addr + "/readyz")
	if err != nil {
		return false
	}
	defer func() { _ = got.Body.Close() }()
	return got.StatusCode == http.StatusOK
}

// web 用网页登录调一个网页接口，必须成功。
func (w *walk) web(path string, in any) map[string]any {
	w.t.Helper()
	raw, err := json.Marshal(in)
	require.NoError(w.t, err)
	r, err := http.NewRequestWithContext(w.t.Context(), http.MethodPost, "http://"+w.addr+"/admin/v1/"+path, bytes.NewReader(raw))
	require.NoError(w.t, err)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+w.token)
	got, err := http.DefaultClient.Do(r)
	require.NoError(w.t, err)
	defer func() { _ = got.Body.Close() }()
	out := map[string]any{}
	require.NoError(w.t, json.NewDecoder(got.Body).Decode(&out))
	require.Equal(w.t, 200, got.StatusCode, path, out["reason"])
	return out
}

// step 运行一次命令行，核对退出码和输出里的一段文字。家目录是临时的，不碰真实的钥匙串和登录信息。
func (w *walk) step(want int, part string, args ...string) string {
	w.t.Helper()
	cmd := exec.Command(w.cli, args...)
	cmd.Env = []string{"HOME=" + w.home, "PATH=/usr/bin:/bin", "DBUS_SESSION_BUS_ADDRESS=fake"}
	raw, _ := cmd.CombinedOutput()
	out := string(raw)
	require.NotContains(w.t, out, "oshrm_pat_")
	require.Equal(w.t, want, cmd.ProcessState.ExitCode(), out)
	require.Contains(w.t, out, part)
	w.t.Logf("oshrm %s → %d", args[0], want)
	return out
}

// shortCode 输出里给本人核对的短码。
var shortCode = regexp.MustCompile(`[A-Z]{4}-[A-Z]{4}`)

// signIn 发起、本人在网页允许、取回。允许以前来取还在等。
func (w *walk) signIn() {
	w.t.Helper()
	code := shortCode.FindString(w.step(10, `"status":"pending_login"`, "login", "--server", "http://"+w.addr, "--no-wait"))
	w.step(10, `"status":"pending_login"`, "login", "--complete")
	view := w.web("agent-logins/view", map[string]any{"userCode": code})
	require.Equal(w.t, "cli", view["channel"])
	book := view["books"].([]any)[0].(map[string]any)
	require.Equal(w.t, "模拟账套", book["name"])
	got := w.web("agent-logins/decide", map[string]any{"userCode": code, "decision": "ALLOW", "days": 30, "bookId": book["bookId"], "requestKey": "allow",
		"scopes": []string{"profile:self", "todo:self", "org:read", "position:read"}})
	require.Equal(w.t, "ALLOW", got["decision"])
	// 两次查询要隔够时间。
	time.Sleep(5 * time.Second)
	w.step(0, `"book":"模拟账套"`, "login", "--complete")
	w.step(0, `"daysLeft":`, "status")
	require.NotContains(w.t, w.logs(), code)
}

// saved 从临时家目录取出令牌，用来核对后端的输出里没有它。
func (w *walk) saved() string {
	w.t.Helper()
	raw, err := os.ReadFile(filepath.Join(w.home, ".config", "oshrm", "credentials.json"))
	require.NoError(w.t, err)
	token := regexp.MustCompile(`oshrm_pat_[A-Za-z0-9_-]{43}`).FindString(string(raw))
	require.NotEmpty(w.t, token)
	return token
}
