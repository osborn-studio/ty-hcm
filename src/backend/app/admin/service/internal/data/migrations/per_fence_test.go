// 升级围栏只在真实安装会话上核对允许版本、安装身份、停写、旧写者与在途租约。
// 依赖拟增的 VerifyPERFence(ctx context.Context, db *sql.DB, fence PERFence) error，未实现前编译失败即红灯。
package migrations

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
)

// fenceRoleFunction 是随机模式内建角函数的定义，角色名和口令由服务端以 %I、%L 引用。
const fenceRoleFunction = `(p_name text, p_password text) RETURNS void LANGUAGE plpgsql AS $body$
 BEGIN EXECUTE format('CREATE ROLE %I WITH LOGIN PASSWORD %L', p_name, p_password); END $body$`

// fenceState 是系统目录和活动视图中一个角色的实际状态。
type fenceState struct {
	exists   bool // 角色真实存在
	canLogin bool // 角色当前允许登录
	sessions int  // 以该角色登录的连接数
}

// fenceIdentity 保存可登录临时角色的名字和运行期随机口令。
type fenceIdentity struct {
	name     string // 随机角色名
	password string // 仅用于本次连接的随机口令，禁止输出
}

// fenceLab 保存本轮测试的随机模式、管理连接和已成功建立的角色。
type fenceLab struct {
	admin     *sql.DB       // 建立和释放角色的管理连接
	target    *url.URL      // 派生临时角色连接的核准地址
	schema    string        // 本次复用的随机模式
	function  string        // 建角函数的严格引用
	installer fenceIdentity // 本次真实登录的安装角色
	roles     []string      // 本次成功建立的角色名，按建立顺序登记
}

// fenceCase 是单项不合格的输入变体，只改动合格围栏的一个条件。
type fenceCase struct {
	name   string          // 场景名
	change func(*PERFence) // 对合格围栏的单项改动
}

// TestPER0003FenceQualifiedInstaller 合格围栏只在真实安装会话上放行，任一输入条件失守即拒绝。
func TestPER0003FenceQualifiedInstaller(t *testing.T) {
	lab := fenceLabDB(t)
	db := lab.asInstaller(t)
	fence := lab.qualified(lab.noLoginRole(t), lab.noLoginRole(t))
	// 先证安装身份、冻结和旧写者均合格的围栏在真实安装会话上放行。
	fenceAccepted(t, db, fence)
	for _, item := range fenceInvalidInputs() {
		changed := fence
		item.change(&changed)
		t.Run(item.name, func(t *testing.T) { fenceRejected(t, db, changed) })
	}
	// 逐项拒绝后会话仍然合格；缺少连接不得冒充已经核对。
	fenceAccepted(t, db, fence)
	fenceRejected(t, nil, fence)
}

// TestPER0003FenceRejectsIdentityMismatch 会话不是安装者，或 current_user 与 session_user 分离时拒绝。
func TestPER0003FenceRejectsIdentityMismatch(t *testing.T) {
	lab := fenceLabDB(t)
	parent := lab.noLoginRole(t)
	retired := lab.noLoginRole(t)
	db := lab.asInstaller(t)
	// 安装者加入 parent 后才能切换 current_user，session_user 保持安装者。
	mustExec(t, lab.admin, "GRANT "+pq.QuoteIdentifier(parent)+" TO "+pq.QuoteIdentifier(lab.installer.name))
	// 固定单连接，SET ROLE 只作用于后续核对的同一条会话。
	db.SetMaxOpenConns(1)
	fenceSwitchIdentity(t, db, lab.qualified(retired), parent)
	// 管理连接自称安装者：真实会话不是安装者时同样拒绝。
	fenceRejected(t, lab.admin, lab.qualified(retired))
}

// TestPER0003FenceRetiredWriters 旧写者必须真实存在、已禁止登录且没有残留连接，纠正后才放行。
func TestPER0003FenceRetiredWriters(t *testing.T) {
	lab := fenceLabDB(t)
	db := lab.asInstaller(t)
	// 名单里不存在的角色名，包括空名，不能只凭名单放行。
	missing := fenceName()
	lab.requireState(t, missing, fenceState{})
	fenceRejected(t, db, lab.qualified(missing))
	fenceRejected(t, db, lab.qualified(""))
	// 仍可登录的旧写者被拒绝，禁止登录后同一围栏放行。
	live := lab.loginRole(t)
	lab.requireState(t, live.name, fenceState{exists: true, canLogin: true})
	fenceRejected(t, db, lab.qualified(live.name))
	mustExec(t, lab.admin, "ALTER ROLE "+pq.QuoteIdentifier(live.name)+" NOLOGIN")
	lab.requireState(t, live.name, fenceState{exists: true})
	fenceAccepted(t, db, lab.qualified(live.name))
	// 已禁止登录但连接未断的旧写者仍然阻断安装。
	fenceResidualSession(t, lab, db)
}

// fenceInvalidInputs 每项只改动合格围栏的一个条件，其余保持合格。
func fenceInvalidInputs() []fenceCase {
	return []fenceCase{
		// 允许版本固定为 0010，旧版、未发行、空值和不补零的写法都不接受。
		{"版本 0009", func(f *PERFence) { f.Version = "0009" }},
		{"版本 0011", func(f *PERFence) { f.Version = "0011" }},
		{"版本为空", func(f *PERFence) { f.Version = "" }},
		{"版本不补零", func(f *PERFence) { f.Version = "10" }},
		// 安装身份、冻结和在途租约逐项失守。
		{"安装者为空", func(f *PERFence) { f.Installer = "" }},
		{"部署未冻结", func(f *PERFence) { f.Frozen = false }},
		{"租约在途", func(f *PERFence) { f.InFlight = 1 }},
		{"在途数为负", func(f *PERFence) { f.InFlight = -1 }},
		// 旧写者名单不能为空，也不能混入安装者本人。
		{"旧写者名单为空", func(f *PERFence) { f.Retired = nil }},
		{"旧写者零长度", func(f *PERFence) { f.Retired = []string{} }},
		{"安装者混入旧写者", func(f *PERFence) { f.Retired = []string{f.Retired[0], f.Installer, f.Retired[1]} }},
	}
}

// fenceSwitchIdentity 同一会话先合格、切换后拒绝、复位后恢复，证明拒绝只源于身份不符。
func fenceSwitchIdentity(t *testing.T, db *sql.DB, fence PERFence, parent string) {
	t.Helper()
	fenceAccepted(t, db, fence)
	fenceSetRole(t, db, parent)
	// current_user 已变为 parent 而 session_user 仍是安装者，两个方向都不得通过。
	fenceRejected(t, db, fence)
	fenceRejected(t, db, PERFence{Installer: parent, Version: fence.Version, Frozen: fence.Frozen, Retired: fence.Retired})
	// 复位后同一围栏恢复合格。
	mustExec(t, db, "RESET ROLE")
	fenceAccepted(t, db, fence)
}

// fenceSetRole 以严格引用切换 current_user，session_user 保持登录角色。
func fenceSetRole(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	mustExec(t, db, "SET ROLE "+pq.QuoteIdentifier(name))
}

// fenceResidualSession 旧写者以真实登录保持连接后再被禁止登录：重启进不来、连接未断仍阻断，断开后放行。
func fenceResidualSession(t *testing.T, lab *fenceLab, db *sql.DB) {
	t.Helper()
	old := lab.loginRole(t)
	residual := lab.login(t, old)
	// 等管理连接在活动视图中看到这条真实会话。
	lab.requireState(t, old.name, fenceState{exists: true, canLogin: true, sessions: 1})
	mustExec(t, lab.admin, "ALTER ROLE "+pq.QuoteIdentifier(old.name)+" NOLOGIN")
	lab.requireState(t, old.name, fenceState{exists: true, sessions: 1})
	// 旧程序重启后用原口令也登录不进来，但原连接仍在，围栏必须拒绝。
	fenceLoginRefused(t, lab, old)
	fenceRejected(t, db, lab.qualified(old.name))
	// 关闭旧写者连接并等待活动视图不再列出它。
	checkOK(t, residual.Close())
	lab.awaitNoSession(t, old.name)
	fenceAccepted(t, db, lab.qualified(old.name))
}

// fenceLoginRefused 被禁止登录的旧写者用原口令也登录不进来，证明旧程序重启后无法恢复写入。
func fenceLoginRefused(t *testing.T, lab *fenceLab, who fenceIdentity) {
	t.Helper()
	db, err := sql.Open("postgres", lab.roleDSN(who))
	if err != nil {
		t.Fatal("打开被拒连接失败")
	}
	t.Cleanup(func() { checkOK(t, db.Close()) })
	// 只接受登录资格被拒的 SQLSTATE，口令错误或连接故障不能冒充禁止登录。
	var code interface{ SQLState() string }
	if err = db.PingContext(t.Context()); !errors.As(err, &code) || code.SQLState() != "28000" {
		t.Fatalf("被禁角色重新登录未被拒绝: %v", err)
	}
}

// fenceAccepted 要求围栏放行合格条件。
func fenceAccepted(t *testing.T, db *sql.DB, fence PERFence) {
	t.Helper()
	if err := VerifyPERFence(t.Context(), db, fence); err != nil {
		t.Fatalf("围栏拒绝了合格的安装条件: %v", err)
	}
}

// fenceRejected 要求围栏阻断安装，任何错误都算未放行。
func fenceRejected(t *testing.T, db *sql.DB, fence PERFence) {
	t.Helper()
	if err := VerifyPERFence(t.Context(), db, fence); err == nil {
		t.Fatal("围栏放行了不合格的安装条件")
	}
}

// fenceLabDB 复用随机模式，只在核准的隔离实例上准备临时角色夹具。
func fenceLabDB(t *testing.T) *fenceLab {
	t.Helper()
	target := fenceTarget(t)
	admin := isolatedDB(t)
	fenceVerifyServer(t, admin, target)
	fenceRequireCreator(t, admin)
	lab := &fenceLab{admin: admin, target: target}
	// 逆序释放本次成功建立的角色，先于连接和模式的回收执行。
	t.Cleanup(func() { lab.release(t) })
	lab.installRoleFunction(t)
	return lab
}

// fenceTarget 只允许已登记的本机测试库，第 1 批使用独立的 IPv4 回环实例。
func fenceTarget(t *testing.T) *url.URL {
	t.Helper()
	target := isolatedDSN(t)
	port := target.Port()
	// 端口或库名不符即失败，不建立也不释放任何角色。
	batchOne := target.Hostname() == "127.0.0.1" && port == "55489"
	if target.Path != "/plat_test" || (port != "55488" && port != "55647" && !batchOne) {
		t.Fatal("临时角色仅限已登记的本机隔离测试库")
	}
	return target
}

// fenceVerifyServer 按数据库自报的库名和端口复核目标，防止转发指向其他集群。
func fenceVerifyServer(t *testing.T, db *sql.DB, target *url.URL) {
	t.Helper()
	var name string
	var port int
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT current_database(),inet_server_port()").Scan(&name, &port))
	// 自报信息必须与核准地址完全一致，异常时不输出连接信息。
	if "/"+name != target.Path || strconv.Itoa(port) != target.Port() {
		t.Fatal("隔离实例自报的库或端口与核准目标不符")
	}
}

// fenceRequireCreator 只有能建立角色的连接才继续，否则无法构造真实角色。
func fenceRequireCreator(t *testing.T, db *sql.DB) {
	t.Helper()
	var allowed bool
	checkOK(t, db.QueryRowContext(t.Context(), "SELECT rolsuper OR rolcreaterole FROM pg_roles WHERE rolname=current_user").Scan(&allowed))
	if !allowed {
		t.Fatal("当前连接无权建立临时角色，围栏未验证")
	}
}

// installRoleFunction 在本次随机模式内安装建角函数，口令不经客户端拼接。
func (l *fenceLab) installRoleFunction(t *testing.T) {
	t.Helper()
	checkOK(t, l.admin.QueryRowContext(t.Context(), "SELECT current_schema()").Scan(&l.schema))
	l.function = pq.QuoteIdentifier(l.schema) + "." + pq.QuoteIdentifier("fence_login_role")
	mustExec(t, l.admin, "CREATE FUNCTION "+l.function+fenceRoleFunction)
}

// asInstaller 建立独立的随机安装角色，并以真实登录返回其连接。
func (l *fenceLab) asInstaller(t *testing.T) *sql.DB {
	t.Helper()
	l.installer = l.loginRole(t)
	return l.login(t, l.installer)
}

// qualified 生成除旧写者名单外全部合格的围栏，安装者为本次真实登录的角色。
func (l *fenceLab) qualified(retired ...string) PERFence {
	return PERFence{Installer: l.installer.name, Version: "0010", Frozen: true, Retired: retired}
}

// noLoginRole 建立禁止登录的随机角色，核实目录状态后登记待释放。
func (l *fenceLab) noLoginRole(t *testing.T) string {
	t.Helper()
	name := l.absentName(t)
	mustExec(t, l.admin, "CREATE ROLE "+pq.QuoteIdentifier(name)+" NOLOGIN")
	l.roles = append(l.roles, name)
	l.requireState(t, name, fenceState{exists: true})
	return name
}

// loginRole 以运行期随机口令建立可登录的随机角色，口令只经绑定参数交给服务端。
func (l *fenceLab) loginRole(t *testing.T) fenceIdentity {
	t.Helper()
	who := fenceIdentity{name: l.absentName(t), password: rand.Text()}
	_, err := l.admin.ExecContext(t.Context(), "SELECT "+l.function+"($1,$2)", who.name, who.password)
	checkOK(t, err)
	l.roles = append(l.roles, who.name)
	return who
}

// absentName 确认随机名未被任何既有角色占用，绝不接管已有角色。
func (l *fenceLab) absentName(t *testing.T) string {
	t.Helper()
	name := fenceName()
	if l.state(t, name).exists {
		t.Fatal("随机角色名与既有角色冲突")
	}
	return name
}

// fenceName 生成带固定前缀的随机角色名，只含小写字母和数字。
func fenceName() string {
	return "fence_" + strings.ToLower(rand.Text())
}

// login 以真实登录建立角色连接，并复核 current_user 与 session_user 都是该角色。
func (l *fenceLab) login(t *testing.T, who fenceIdentity) *sql.DB {
	t.Helper()
	db, err := sql.Open("postgres", l.roleDSN(who))
	if err != nil {
		t.Fatal("打开临时角色连接失败")
	}
	// 角色连接先于角色释放关闭。
	t.Cleanup(func() { checkOK(t, db.Close()) })
	var current, session string
	err = db.QueryRowContext(t.Context(), "SELECT current_user,session_user").Scan(&current, &session)
	if err != nil || current != who.name || session != who.name {
		t.Fatalf("临时角色未按预期登录: %v", err)
	}
	return db
}

// roleDSN 以临时角色和随机口令派生连接串，沿用随机模式的搜索路径。
func (l *fenceLab) roleDSN(who fenceIdentity) string {
	dsn := *l.target
	dsn.User = url.UserPassword(who.name, who.password)
	q := dsn.Query()
	q.Set("search_path", l.schema+",public")
	dsn.RawQuery = q.Encode()
	return dsn.String()
}

// state 从系统目录和活动视图读回角色的实际状态。
func (l *fenceLab) state(t *testing.T, name string) fenceState {
	t.Helper()
	var got fenceState
	checkOK(t, l.admin.QueryRowContext(t.Context(), `SELECT
	 EXISTS(SELECT 1 FROM pg_roles WHERE rolname=$1),
	 COALESCE((SELECT rolcanlogin FROM pg_roles WHERE rolname=$1),false),
	 (SELECT count(*) FROM pg_stat_activity WHERE usename=$1)`, name).Scan(&got.exists, &got.canLogin, &got.sessions))
	return got
}

// requireState 要求角色的实际状态与预期一致，先证夹具再验围栏。
func (l *fenceLab) requireState(t *testing.T, name string, want fenceState) {
	t.Helper()
	if got := l.state(t, name); got != want {
		t.Fatalf("角色实际状态 %+v 与夹具预期 %+v 不符", got, want)
	}
}

// awaitNoSession 在限期内等待活动视图不再列出该角色的连接。
func (l *fenceLab) awaitNoSession(t *testing.T, name string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for l.state(t, name).sessions != 0 {
		// 超过期限视为连接未断，不能当作已清空。
		if time.Now().After(deadline) {
			t.Fatal("旧写者连接未按期结束")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// release 逆序释放本次成功建立的角色。成员关系只授予后建角色，逆序即无依赖。
func (l *fenceLab) release(t *testing.T) {
	t.Helper()
	for i := len(l.roles) - 1; i >= 0; i-- {
		// 清理阶段测试上下文已取消，固定使用后台上下文。
		if _, err := l.admin.ExecContext(context.Background(), "DROP ROLE IF EXISTS "+pq.QuoteIdentifier(l.roles[i])); err != nil {
			t.Errorf("临时角色释放失败: %v", err)
		}
	}
	// 目录中不得残留本次角色，不触碰任何既有角色。
	var left int
	checkOK(t, l.admin.QueryRowContext(context.Background(), "SELECT count(*) FROM pg_roles WHERE rolname = ANY($1)", pq.Array(l.roles)).Scan(&left))
	if left != 0 {
		t.Errorf("临时角色未释放: %d 个", left)
	}
}
