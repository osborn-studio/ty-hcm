//go:build org01live

// 仅限显式启用、独立回环服务与空白合成库。
package server_test

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	// 隔离账套与服务使用项目原有初始化工具。
	"github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopetest"
	"go-wind-admin/app/admin/service/internal/uxisolation"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestORG01Live 按办理顺序驱动独立构建，所有 HTTP 必须通过实际监听器。
func TestORG01Live(t *testing.T) {
	l := openLive(t)
	l.start(t)
	l.verifyEmpty(t)
	approvals := l.samples(t)
	c := l.createMember(t)
	l.memberAccess(t, c)
	l.revokeMember(t, c)
	l.legacy(t, c)
	l.lateSwitch(t, c, approvals[0])
}

// liveCase 进程、目录与真实连接仅属于本次测试。
type liveCase struct {
	*fixture                 // 独立登录和数据库。
	root     string          // 临时样本目录。
	addr     string          // 本次回环地址。
	proc     *exec.Cmd       // 仅控制本人启动的实例。
	client   *http.Transport // 无代理且不跟随重定向。
	t        *testing.T      // 只记状态摘要。
}

// openLive 必须是显式指定的新库，在初始化前复验目录和空白状态。
func openLive(t *testing.T) *liveCase {
	t.Helper()
	raw := os.Getenv("PLAT_DSN")
	ensure(t, uxisolation.ValidateTarget(raw, "demo"))
	validateLiveDB(t, raw)
	db, err := localdb.Open(t.Context(), raw)
	ensure(t, err)
	t.Cleanup(db.Close)
	ensure(t, db.Prepare(t.Context()))
	f := &fixture{db: db, key: rand.Text()[:16]}
	seedLive(t, f)
	addr := liveAddress(t)
	l := &liveCase{fixture: f, addr: addr, root: t.TempDir(), client: &http.Transport{ResponseHeaderTimeout: 15 * time.Second}, t: t}
	f.http = l
	t.Cleanup(func() { l.stop(t) })
	return l
}

// validateLiveDB 数据目录与本轮空库同时匹配才可执行已有初始化流程。
func validateLiveDB(t *testing.T, raw string) {
	want := os.Getenv("ORG01_DATA")
	if !filepath.IsAbs(want) || os.Getenv("ORG01_RUN") == "" || os.Getenv("PLAT_TEST_DSN") != "" {
		t.Fatal("隔离配置缺失")
	}
	db, err := sql.Open("postgres", raw)
	ensure(t, err)
	defer db.Close()
	var path string
	var empty bool
	err = db.QueryRowContext(t.Context(), "SELECT current_setting('data_directory'), NOT EXISTS (SELECT 1 FROM pg_tables WHERE schemaname='public')").Scan(&path, &empty)
	if err != nil || filepath.Clean(path) != filepath.Clean(want) || !empty {
		t.Fatal("目标不是本轮专用空库")
	}
}

// liveAddress 由测试终端指定端口，禁止退回默认服务。
func liveAddress(t *testing.T) string {
	port := os.Getenv("PLAT_DIRECTORY_PORT")
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || n == 7788 || strconv.FormatUint(n, 10) != port {
		t.Fatal("无效的专用端口")
	}
	return "127.0.0.1:" + port
}

// seedLive 复用平台原生账号、管理员和独立账套样本。
func seedLive(t *testing.T, f *fixture) {
	ctx := t.Context()
	secret := rand.Text()
	a, err := f.db.Account(ctx, "operator", secret)
	ensure(t, err)
	ensure(t, roles.New(f.db.Client).EnsurePresets(ctx, a.TenantID))
	ensure(t, f.db.BindAdmin(ctx, a))
	scopetest.Grant(t, f.db.Client, scopetest.Principal{Tenant: a.TenantID, User: a.UserID, Member: a.MembershipID})
	data, err := crypto.AesEncrypt([]byte(secret), []byte(f.key), []byte(f.key))
	ensure(t, err)
	f.login = object{"username": "operator", "password": base64.StdEncoding.EncodeToString(data), "grant_type": "password"}
}

// liveFiles 仅给测试进程核准的合成文件，禁止读取其他装配的配置。
var liveFiles = []string{"PLAT_VERIFIED_PEOPLE_FILE", "PLAT_SCOPE_CATALOG_FILE", "PLAT_BOOK_APPROVAL_FILE", "PLAT_ACCESS_CASE_FILE"}

// start 检查端口空闲并核实本次监听进程。
func (l *liveCase) start(t *testing.T) {
	listener, err := net.Listen("tcp4", l.addr)
	ensure(t, err)
	ensure(t, listener.Close())
	bin := "admin-service"
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command(filepath.Join(os.Getenv("HR01_OUT"), bin))
	cmd.Env = l.environment()
	cmd.Dir = l.root
	ensure(t, cmd.Start())
	l.proc = cmd
	until := time.Now().Add(30 * time.Second)
	for time.Now().Before(until) {
		if l.ownsSocket() {
			t.Log("本轮独立服务已核验", cmd.Process.Pid, l.addr)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("未验证监听归属")
}

// environment 不继承默认目录、代理或共享端口。
func (l *liveCase) environment() []string {
	env := []string{"PLAT_WORKSPACE=1", "PLAT_BOOKS=1", "VITE_AES_KEY=" + l.key}
	for _, key := range []string{"PLAT_DIRECTORY_PORT", "PLAT_DSN", "SystemRoot", "PATH", "TEMP", "TMP", "GOROOT", "TZ", "ZONEINFO"} {
		if v := os.Getenv(key); v != "" {
			env = append(env, key+"="+v)
		}
	}
	for _, key := range liveFiles {
		env = append(env, key+"="+filepath.Join(l.root, key))
	}
	return env
}

// ownsSocket 只接受本次子进程独占的回环地址。
func (l *liveCase) ownsSocket() bool {
	if runtime.GOOS == "linux" {
		return l.ownsLinuxSocket()
	}
	out, err := exec.Command("netstat", "-ano", "-p", "TCP").Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		v := strings.Fields(line)
		if len(v) == 5 && v[1] == l.addr && v[3] == "LISTENING" && v[4] == strconv.Itoa(l.proc.Process.Pid) {
			return true
		}
	}
	return false
}

// ownsLinuxSocket 以回环地址与文件描述符的同一套接字核对来宾进程。
func (l *liveCase) ownsLinuxSocket() bool {
	raw, err := os.ReadFile("/proc/net/tcp")
	if err != nil {
		return false
	}
	_, port, _ := net.SplitHostPort(l.addr)
	n, _ := strconv.Atoi(port)
	fds, err := filepath.Glob(fmt.Sprintf("/proc/%d/fd/*", l.proc.Process.Pid))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 9 && fields[1] == fmt.Sprintf("0100007F:%04X", n) && fields[3] == "0A" {
			for _, fd := range fds {
				name, e := os.Readlink(fd)
				if e == nil && name == "socket:["+fields[9]+"]" {
					return true
				}
			}
		}
	}
	return false
}

// stop 关闭本次测试子进程，保留数据库供重启查证。
func (l *liveCase) stop(t *testing.T) {
	l.client.CloseIdleConnections()
	if l.proc == nil {
		return
	}
	ensure(t, l.proc.Process.Kill())
	if err := l.proc.Wait(); err == nil || l.proc.ProcessState == nil {
		t.Fatal("服务结束状态异常")
	}
	l.proc = nil
}

// ServeHTTP 原夹具只生成请求，业务响应必须由专用回环监听器返回。
func (l *liveCase) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.IsAbs() || !strings.HasPrefix(r.URL.Path, "/admin/v1/") {
		l.t.Error("拒绝非本地请求")
		return
	}
	req := r.Clone(r.Context())
	req.URL.Scheme, req.URL.Host, req.Host, req.RequestURI = "http", l.addr, l.addr, ""
	before := l.counts()
	start := time.Now()
	resp, err := l.client.RoundTrip(req)
	if err != nil {
		l.t.Error("独立回环传输失败")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		l.t.Error("不跟随跳转")
		return
	}
	w.WriteHeader(resp.StatusCode)
	n, err := io.Copy(w, resp.Body)
	if err != nil {
		l.t.Error("实服响应不完整")
	}
	l.t.Logf("HTTP %s %s %d %d %s %s %v %v", r.Method, r.URL.Path, resp.StatusCode, n, start.UTC().Format(time.RFC3339Nano), time.Now().UTC().Format(time.RFC3339Nano), before, l.counts())
}

// verifyEmpty 合法空集与配置失败分开，并核对恢复。
func (l *liveCase) verifyEmpty(t *testing.T) {
	l.call(t, allocationMine, nil, 401)
	l.token = l.call(t, "login", l.login, 200)["access_token"].(string)
	start := time.Now()
	v := l.call(t, allocationMine, nil, 200)
	checkPersonalContext(t, v, object{"bookId": "1", "timeZone": "Asia/Shanghai"}, start)
	if sizeOf(v["items"]) != 0 {
		t.Fatal("合成空集异常")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := l.db.Client
	db.HcmBook.Update().SetTimeZone("Missing/City").ExecX(ctx)
	bad := l.call(t, allocationMine, nil, 503)
	if bad["items"] != nil || bad["context"] != nil {
		t.Fatal("故障伪造本人结果")
	}
	db.HcmBook.Update().SetTimeZone("Asia/Kathmandu").ExecX(ctx)
	checkBookRead(t, l.fixture, "1", "Asia/Kathmandu")
	db.HcmBook.Update().SetTimeZone("Asia/Shanghai").ExecX(ctx)
}

// counts 每个真实响应另查控制版本、命令、事件、分配、范围、投影、回执和直授。
func (l *liveCase) counts() [8]int64 {
	c := allocationCase{fixture: l.fixture}
	v := c.counts(l.t)
	db := l.db.Client
	ctx := viewer.NewSystemViewerContext(l.t.Context())
	return [8]int64{v.guard, int64(v.commands), int64(v.events), int64(v.assignments), int64(v.scopes), int64(v.projections), int64(db.DirectoryChange.Query().CountX(ctx)), int64(db.HcmDirectGrant.Query().CountX(ctx))}
}

// install 目录来源仅为同一测试生成的本地合成批准件。
func (l *liveCase) install(t *testing.T, key string) {
	data, err := os.ReadFile(os.Getenv(key))
	ensure(t, err)
	ensure(t, os.WriteFile(filepath.Join(l.root, key), data, 0600))
}

// samples 复用标准开账、人员及独立访问案例。
func (l *liveCase) samples(t *testing.T) []object {
	approvals := approvedOpening(t, l.fixture)
	l.install(t, "PLAT_BOOK_APPROVAL_FILE")
	catalog(t, l.fixture, "live")
	l.install(t, "PLAT_VERIFIED_PEOPLE_FILE")
	c := allocationCase{fixture: l.fixture}
	c.source = c.storeCatalog(t)
	c.publish(t)
	l.install(t, "PLAT_SCOPE_CATALOG_FILE")
	directFile(t, l.fixture, object{"id": "view1", "itemId": "view", "objectId": "a", "title": "一店查看", "text": "合成一店"}, object{"id": "view2", "itemId": "view", "objectId": "b", "title": "二店查看", "text": "合成二店"})
	l.install(t, "PLAT_ACCESS_CASE_FILE")
	return approvals
}

// createMember 500 个码点正常，501 拒绝。首授只选择一家门店。
func (l *liveCase) createMember(t *testing.T) *transactionCase {
	rid := enterpriseMemberRole(t, l.fixture)
	in := editorInput(t, l.fixture)
	in["allocations"] = []object{editorAllocation(rid, "a")}
	data := in["directory"].(object)["data"].(object)
	login := object{"username": data["username"], "password": data["password"], "grant_type": "password"}
	c := &transactionCase{allocationCase: allocationCase{fixture: l.fixture, roleID: rid}}
	before := c.state(t)
	in["reason"] = strings.Repeat("核", 501)
	l.call(t, editorPath+"/preview", in, 400)
	in["reason"] = strings.Repeat("核", 500)
	checkIdentityLine(t, l.call(t, editorPath+"/preview", in, 200), "a", "0")
	if c.state(t) != before {
		t.Fatal("预演残留")
	}
	time.Sleep(time.Second)
	c.id = l.call(t, editorPath+"/apply", in, 200)["id"]
	l.verifyNew(t, c, login)
	return c
}

// verifyNew 目标另登，本人只看实际授权，无管理权。
func (l *liveCase) verifyNew(t *testing.T, c *transactionCase, login object) {
	user := directLogin(t, l.fixture, login)
	checkRoleDates(t, user)
	user.call(t, accessRoot+"use", object{"caseId": "view1"}, 200)
	user.call(t, accessRoot+"use", object{"caseId": "view2"}, 403)
	editorRejected(t, user, editorPath, 403)
	rejectedAllocation(t, user, c.path(0), 403)
	assertSelection(t, l.call(t, c.path(0), nil, 200), "view", "a", "b")
	assertSelection(t, l.call(t, c.path(uint32(c.id.(float64))), nil, 200), "view", "a")
	editorRead(t, l.fixture, c.id)
}

// memberAccess 不得突破角色上限，预约不能倒填。
func (l *liveCase) memberAccess(t *testing.T, c *transactionCase) {
	in := c.request(t, "b")
	row := in["allocations"].([]object)[0]
	save := row["until"]
	row["until"] = time.Now().UTC().Add(12 * time.Hour).Format(time.RFC3339)
	l.call(t, editorPath+"/preview", in, 400)
	row["until"] = save
	begin := time.Now().UTC().Add(time.Minute)
	row["from"] = begin.In(time.FixedZone("UTC+05:45", 20700)).Format(time.RFC3339Nano)
	p := l.call(t, editorPath+"/preview", in, 200)["allocations"].([]any)[0].(object)["review"].(object)
	line := p["afterRows"].([]any)[0].(object)
	if line["from"] != begin.Format(time.RFC3339Nano) || line["immediate"] == true || p["beforeCount"] != float64(1) {
		t.Fatal("预约核对异常")
	}
	row["from"] = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	l.call(t, editorPath+"/apply", in, 400)
}

// revokeMember 预演、确认和历史回读分别核验。
func (l *liveCase) revokeMember(t *testing.T, c *transactionCase) {
	in := c.request(t, "a")
	in["allocations"] = []object{{"roleId": c.roleID, "action": "REVOKE", "sourceVersion": "v1"}}
	r := l.call(t, editorPath+"/preview", in, 200)["allocations"].([]any)[0].(object)["review"].(object)
	if sizeOf(r["beforeRows"]) != 1 || sizeOf(r["afterRows"]) != 0 {
		t.Fatal("撤回两侧不符")
	}
	l.call(t, editorPath+"/apply", in, 200)
	if sizeOf(editorRead(t, l.fixture, c.id)["previousAssignments"]) < 1 {
		t.Fatal("未回读历史")
	}
}

// legacy 对照旧票据、重放和已停用的旧上限两口。
func (l *liveCase) legacy(t *testing.T, c *transactionCase) {
	uid := uint32(c.id.(float64))
	row := c.input(t, uid, choice("view", "a"))
	row["until"] = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	p := l.call(t, allocationPreview, row, 200)
	if p["review"] != nil || p["ticket"] == "" {
		t.Fatal("旧预演改变")
	}
	confirm := object{"roleId": c.roleID, "action": "ASSIGN", "userId": uid, "requestKey": row["requestKey"], "ticket": p["ticket"]}
	before := c.counts(t)
	receipt := l.call(t, allocationChange, confirm, 200)
	if l.call(t, allocationChange, confirm, 200)["recordId"] != receipt["recordId"] {
		t.Fatal("重复票据回执漂移")
	}
	c.once(t, before)
	checkLegacyImpact(t, l.fixture, c.roleID, uid)
}

// lateSwitch 先开分账，再验证旧预演在换账后不可移用。
func (l *liveCase) lateSwitch(t *testing.T, c *transactionCase, approval object) {
	b := l.call(t, "books", bookPayload(approval, "LIVE"), 200)
	in := c.request(t, "b")
	l.call(t, editorPath+"/preview", in, 200)
	before := c.state(t)
	c.delayedRequest(t, in, b["id"])
	l.call(t, editorPath+"/apply", in, 403)
	selectForTest(t, l.fixture, "1")
	l.call(t, editorPath+"/apply", in, 409)
	if c.state(t) != before {
		t.Fatal("切换后意外提交")
	}
}
