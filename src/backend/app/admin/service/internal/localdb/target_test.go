// 部署库登记只测核对规则和假驱动应答，标为 Database 的用例才连接本机测试库。
package localdb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// 合成的部署目标，不对应任何真实地址。
const (
	deployedAddr = "db:5432/hrm_trial"
	deployedDSN  = "postgres://hrm_app:synthetic@db:5432/hrm_trial?sslmode=disable"
	developDSN   = "postgres://127.0.0.1:56432/plat_dev?sslmode=disable"
)

// targetEnv 固定登记值，其余变量按名称和取值成对给出。
func targetEnv(allow, mark string, more ...string) func(string) string {
	values := map[string]string{"PLAT_DB_TARGET": allow, "PLAT_DB_MARK": mark}
	// 附加变量用于模拟驱动自己读取的环境。
	for i := 0; i+1 < len(more); i += 2 {
		values[more[i]] = more[i+1]
	}
	return func(name string) string { return values[name] }
}

// refuseTarget 核对目标被拒绝，且报错不带口令、主机和库名。
func refuseTarget(t *testing.T, raw string, env func(string) string, want error) {
	t.Helper()
	got, err := openTarget(raw, env)
	require.ErrorIs(t, err, want, raw)
	require.Nil(t, got.url)
	// 固定文案之外不能夹带连接信息。
	for _, secret := range []string{"synthetic", "hrm_app", "hrm_trial", "db:5432", "postgres://"} {
		require.NotContains(t, err.Error(), secret)
	}
}

// TestTargetLocal 两个变量都没设时只认本机开发库，与原规则相同。
func TestTargetLocal(t *testing.T) {
	got, err := openTarget(developDSN, targetEnv("", ""))
	require.NoError(t, err)
	require.Equal(t, developDSN, got.url.String())
	require.Empty(t, got.mark)
	// 测试库、其他库名和其他主机仍然拒绝。
	for _, raw := range []string{"", deployedDSN, "postgres://127.0.0.1:56432/plat_test", "postgres://127.0.0.1/hrm_trial",
		"postgres://db/plat_dev", "postgres://127.0.0.1/plat_dev?options=bad"} {
		refuseTarget(t, raw, targetEnv("", ""), errTarget)
	}
	// 本机用法不检查驱动自己的变量，避免改变现有行为。
	_, err = openTarget(developDSN, targetEnv("", "", "PGOPTIONS", "-c work_mem=8MB"))
	require.NoError(t, err)
}

// TestTargetHalf 只登记一项时一律拒绝，本机开发库也不例外。
func TestTargetHalf(t *testing.T) {
	for _, raw := range []string{deployedDSN, developDSN} {
		refuseTarget(t, raw, targetEnv(deployedAddr, ""), errDeployed)
		refuseTarget(t, raw, targetEnv("", "trial"), errDeployed)
	}
}

// TestTargetDeployed 登记值与连接地址逐字相同时通过，并带出要核对的标记。
func TestTargetDeployed(t *testing.T) {
	for _, raw := range []string{deployedDSN, strings.TrimSuffix(deployedDSN, "?sslmode=disable")} {
		got, err := openTarget(raw, targetEnv(deployedAddr, "trial"))
		require.NoError(t, err)
		require.Equal(t, raw, got.url.String())
		require.Equal(t, "trial", got.mark)
	}
}

// TestTargetMismatch 主机、端口、库名有一处不同就拒绝，大小写和空格也算不同。
func TestTargetMismatch(t *testing.T) {
	for _, allow := range []string{"db2:5432/hrm_trial", "db:5433/hrm_trial", "db:5432/hrm_prod", "DB:5432/hrm_trial",
		"db:5432/HRM_TRIAL", " db:5432/hrm_trial", "db:5432/hrm_trial ", "db:5432/hrm_trial/", "db/hrm_trial", "db:5432", " "} {
		refuseTarget(t, deployedDSN, targetEnv(allow, "trial"), errDeployed)
	}
	// 登记了部署库以后，不能再顺手连接本机开发库。
	refuseTarget(t, developDSN, targetEnv(deployedAddr, "trial"), errDeployed)
}

// reservedTargets 连接地址与登记值的组合，端口、库名或连接参数不合规。
var reservedTargets = map[string]string{
	"postgres://db/hrm_trial":                                "db/hrm_trial",
	"postgres://db:/hrm_trial":                               "db:/hrm_trial",
	"postgres://db:0/hrm_trial":                              "db:0/hrm_trial",
	"postgres://:5432/hrm_trial":                             ":5432/hrm_trial",
	"postgres://db:5432/":                                    "db:5432/",
	"postgres://db:5432":                                     "db:5432",
	"postgres://db:5432/plat_dev":                            "db:5432/plat_dev",
	"postgres://127.0.0.1:5432/plat_test":                    "127.0.0.1:5432/plat_test",
	"postgres://db,other:5432/hrm_trial":                     "db,other:5432/hrm_trial",
	"postgres://db:5432/hrm/trial":                           "db:5432/hrm/trial",
	"postgres://db:5432/hrm%5Ftrial":                         deployedAddr,
	"postgresql://db:5432/hrm_trial":                         deployedAddr,
	"postgres://db:5432/hrm_trial#x":                         deployedAddr,
	"postgres://db:5432/hrm_trial?host=other":                deployedAddr,
	"postgres://db:5432/hrm_trial?sslmode=require":           deployedAddr,
	"postgres://db:5432/hrm_trial?sslmode=disable&options=x": deployedAddr,
	"postgres://hrm_app:synthetic@db:bad/hrm_trial":          "db:bad/hrm_trial",
}

// TestTargetReserved 登记值与地址相同也不够，端口、库名和连接参数仍要合规。
func TestTargetReserved(t *testing.T) {
	for raw, allow := range reservedTargets {
		refuseTarget(t, raw, targetEnv(allow, "trial"), errDeployed)
	}
}

// TestTargetDriverEnv 驱动会从环境改写主机或会话参数，部署库一律不允许。
func TestTargetDriverEnv(t *testing.T) {
	for _, name := range []string{"PGHOSTADDR", "PGSERVICE", "PGOPTIONS"} {
		refuseTarget(t, deployedDSN, targetEnv(deployedAddr, "trial", name, "192.0.2.9"), errDeployed)
	}
}

// TestTargetOpenTest 登记部署库后，测试入口对部署地址仍然拒绝。
func TestTargetOpenTest(t *testing.T) {
	t.Setenv("PLAT_DB_TARGET", deployedAddr)
	t.Setenv("PLAT_DB_MARK", "trial")
	db, err := OpenTest(t.Context(), deployedDSN)
	require.ErrorIs(t, err, errTarget)
	require.Nil(t, db)
}

// fakeDatabase 是只应答一行或固定失败的假驱动，不建立网络连接。
type fakeDatabase struct {
	row []driver.Value // 每次查询返回的唯一一行
	err error          // 非空时连接直接失败
}

// Connect 按预设返回假连接或错误。
func (f *fakeDatabase) Connect(context.Context) (driver.Conn, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &fakeSession{row: f.row}, nil
}

// Driver 不支持按名称打开。
func (f *fakeDatabase) Driver() driver.Driver { return nil }

// fakeSession 既是假连接，也是它返回的单行结果。
type fakeSession struct {
	row  []driver.Value // 待返回的一行
	done bool           // 该行是否已经读出
}

// Prepare 本例不使用预处理语句。
func (s *fakeSession) Prepare(string) (driver.Stmt, error) { return nil, errors.New("未实现") }

// Begin 本例不使用事务。
func (s *fakeSession) Begin() (driver.Tx, error) { return nil, errors.New("未实现") }

// Close 没有需要释放的资源。
func (s *fakeSession) Close() error { return nil }

// QueryContext 每次查询都返回同一行。
func (s *fakeSession) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &fakeSession{row: s.row}, nil
}

// Columns 列名不参与核对，只保证列数一致。
func (s *fakeSession) Columns() []string { return make([]string, len(s.row)) }

// Next 读出唯一一行后结束。
func (s *fakeSession) Next(dest []driver.Value) error {
	if s.done {
		return io.EOF
	}
	s.done = true
	copy(dest, s.row)
	return nil
}

// TestTargetMark 连接后核对库名和标记，不同或缺失都拒绝，本机开发库不检查标记。
func TestTargetMark(t *testing.T) {
	t.Setenv("PLAT_DB_MAX_OPEN_CONNS", "")
	for _, c := range []struct {
		name   string // 实际库名
		stored string // 库内标记，没有设置时数据库返回空
		mark   string // 登记的标记
		want   error  // 预期错误
	}{
		{"hrm_trial", "trial", "trial", nil},
		{"hrm_trial", "production", "trial", errMark},
		{"hrm_trial", "Trial", "trial", errMark},
		{"hrm_trial", "", "trial", errMark},
		{"hrm_other", "trial", "trial", errTarget},
		{"hrm_trial", "", "", nil},
		{"hrm_trial", "production", "", nil},
	} {
		db := sql.OpenDB(&fakeDatabase{row: []driver.Value{c.name, int64(90), c.stored}})
		require.ErrorIs(t, configurePool(t.Context(), db, "/hrm_trial", c.mark), c.want, c)
		require.NoError(t, db.Close())
	}
}

// TestTargetPool 连接数上限的原规则不变。
func TestTargetPool(t *testing.T) {
	db := sql.OpenDB(&fakeDatabase{row: []driver.Value{"plat_dev", int64(60), ""}})
	defer func() { require.NoError(t, db.Close()) }()
	t.Setenv("PLAT_DB_MAX_OPEN_CONNS", "")
	require.NoError(t, configurePool(t.Context(), db, "/plat_dev", ""))
	require.Equal(t, 20, db.Stats().MaxOpenConnections)
	// 超过总量三分之一仍然拒绝。
	t.Setenv("PLAT_DB_MAX_OPEN_CONNS", "21")
	require.Error(t, configurePool(t.Context(), db, "/plat_dev", ""))
}

// countDials 在本机空闲端口上只记录并关闭连接，返回地址和次数。
func countDials(t *testing.T) (string, *atomic.Int32) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	var count atomic.Int32
	go func() {
		// 监听关闭后退出。
		for c, err := l.Accept(); err == nil; c, err = l.Accept() {
			count.Add(1)
			_ = c.Close()
		}
	}()
	return l.Addr().String(), &count
}

// openRegistered 以给定登记值走正式入口，返回连接错误。
func openRegistered(t *testing.T, raw, allow, mark string) error {
	t.Helper()
	t.Setenv("PLAT_DB_TARGET", allow)
	t.Setenv("PLAT_DB_MARK", mark)
	db, err := Open(t.Context(), raw)
	require.Nil(t, db)
	return err
}

// TestTargetOpen 正式入口只在登记完整时才发起连接，失败时不透露连接信息。
func TestTargetOpen(t *testing.T) {
	addr, count := countDials(t)
	secret := rand.Text()
	raw := "postgres://hrm_app:" + secret + "@" + addr + "/hrm_trial?sslmode=disable"
	require.ErrorIs(t, openRegistered(t, raw, "", ""), errTarget)
	// 库名登记错误时也不能碰到目标。
	require.ErrorIs(t, openRegistered(t, raw, addr+"/hrm_other", "trial"), errDeployed)
	require.Zero(t, count.Load())
	// 登记正确后才连接，本例的假端口不是数据库，所以仍然失败。
	err := openRegistered(t, raw, addr+"/hrm_trial", "trial")
	require.Error(t, err)
	require.Positive(t, count.Load())
	for _, text := range []string{secret, addr, "hrm_trial", "hrm_app"} {
		require.NotContains(t, err.Error(), text)
	}
}

// markedURL 用会话参数模拟库内标记，不修改测试库本身的设置。
func markedURL(t *testing.T, stored string) *url.URL {
	t.Helper()
	raw := os.Getenv("PLAT_TEST_DSN")
	// 没有测试库时跳过，不能用开发库代替。
	if raw == "" {
		t.Skip("未提供专用测试库")
	}
	u, err := url.Parse(raw)
	require.True(t, err == nil && validTarget(raw) && u.Path == "/plat_test", "不是本机测试库")
	q := u.Query()
	if stored != "" {
		q.Set("plat.mark", stored)
	}
	u.RawQuery = q.Encode()
	return u
}

// TestDatabaseMark 在真实 PostgreSQL 上核对标记相同、不同和缺失三种情况。
func TestDatabaseMark(t *testing.T) {
	for _, c := range []struct {
		name   string // 用例名
		stored string // 会话中的标记
		want   error  // 预期错误
	}{{"相同", "trial", nil}, {"不同", "production", errMark}, {"缺失", "", errMark}} {
		t.Run(c.name, func(t *testing.T) { checkMark(t, markedURL(t, c.stored), c.want) })
	}
}

// checkMark 连接后核对结果，拒绝时不返回可用连接，报错不含口令和主机。
func checkMark(t *testing.T, u *url.URL, want error) {
	t.Helper()
	db, err := connectMarked(t.Context(), u, "trial")
	require.ErrorIs(t, err, want)
	if want == nil {
		db.Close()
		return
	}
	require.Nil(t, db)
	secret, _ := u.User.Password()
	require.False(t, strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), u.Host))
}

// storedMarks 返回测试库上已经保存的库级标记数量。
func storedMarks(t *testing.T, db *Database) int {
	t.Helper()
	var count int
	const q = `SELECT count(*) FROM pg_db_role_setting s JOIN pg_database d ON d.oid = s.setdatabase, unnest(s.setconfig) v
WHERE d.datname = current_database() AND v LIKE 'plat.mark=%'`
	// 清理阶段测试上下文已取消，这里使用独立上下文。
	require.NoError(t, db.db.QueryRowContext(context.Background(), q).Scan(&count))
	return count
}

// resetMark 去掉库级标记并确认没有残留，测试失败时也会执行。
func resetMark(t *testing.T, db *Database) {
	t.Helper()
	defer db.Close()
	_, err := db.db.ExecContext(context.Background(), "ALTER DATABASE plat_test RESET plat.mark")
	require.NoError(t, err)
	require.Zero(t, storedMarks(t, db))
}

// TestDatabaseMarkSetting 用部署时的同一条语句设置库级标记，新连接应读到它，结束后还原。
func TestDatabaseMarkSetting(t *testing.T) {
	db, err := connect(t.Context(), markedURL(t, ""))
	require.NoError(t, err)
	// 已有标记说明库被别处使用，不能覆盖。
	if storedMarks(t, db) != 0 {
		db.Close()
		t.Fatal("测试库已有库级标记，没有改动")
	}
	_, err = db.db.ExecContext(t.Context(), "ALTER DATABASE plat_test SET plat.mark = 'trial'")
	var denied *pq.Error
	// 没有权限时什么都没有改，只能由会话参数一例代替。
	if errors.As(err, &denied) && denied.Code == "42501" {
		db.Close()
		t.Skip("测试账号不能设置库级标记，没有实测数据库级设置")
	}
	t.Cleanup(func() { resetMark(t, db) })
	require.NoError(t, err)
	checkMark(t, markedURL(t, ""), nil)
	checkMark(t, markedURL(t, "production"), errMark)
}
