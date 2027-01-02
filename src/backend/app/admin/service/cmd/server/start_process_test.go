// 用真实二进制逐个启动失败，核对日志只有代号，不带连接信息。
package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"maps"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/startstage"
)

// startCase 是一次预期失败的启动。
type startCase struct {
	name string            // 用例名
	want startstage.Stage  // 预期代号
	args []string          // 命令参数
	env  map[string]string // 与正确配置不同的部分
}

// startSite 保存真实二进制、正确的配置和不能出现在输出里的内容。
type startSite struct {
	bin     string            // 本轮编译的服务程序
	env     map[string]string // 除用例改动外都正确的配置
	secrets []string          // 口令、主机、账号和库名
}

// fail 启动一次，要求退出码为 1、最后一行只有代号、全部输出没有连接信息。
func (s startSite) fail(t *testing.T, c startCase) {
	t.Helper()
	env := maps.Clone(s.env)
	maps.Copy(env, c.env)
	cmd := exec.CommandContext(t.Context(), s.bin, c.args...)
	// 不继承本机环境，只给用例写明的变量。
	cmd.Env = mapToEnv(env)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	require.True(t, errors.As(err, &exit) && exit.ExitCode() == 1, "应以退出码 1 结束")
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	// 前面是日期和时间，后面除代号外不能再有别的内容。
	require.Regexp(t, `^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d PLAT_START_FAILED stage=`+string(c.want)+`$`, lines[len(lines)-1])
	for _, secret := range s.secrets {
		require.False(t, strings.Contains(string(out), secret), "输出带有连接信息")
	}
}

// startDSN 拼出连接串。
func startDSN(user, password, host, name string) string {
	u := url.URL{Scheme: "postgres", User: url.UserPassword(user, password), Host: host, Path: "/" + name, RawQuery: "sslmode=disable"}
	return u.String()
}

// TestStageProcess 不需要数据库的失败：命令、连接目标和连不上。
func TestStageProcess(t *testing.T) {
	password, addr := rand.Text(), freeAddress(t)
	dsn := startDSN("hrm_stage_app", password, addr, "hrm_stage_lib")
	s := startSite{bin: buildCLIBinary(t), secrets: []string{password, addr, "127.0.0.1", "hrm_stage_app", "hrm_stage_lib"},
		env: map[string]string{"PLAT_DSN": dsn, "PLAT_DB_TARGET": addr + "/hrm_stage_lib", "PLAT_DB_MARK": "trial"}}
	// 最后一例地址正确，但端口上没有数据库。
	for _, c := range []startCase{
		{"命令写错", startstage.Command, []string{"setup"}, nil},
		{"部署库误用本机引导", startstage.Command, []string{"init-local"}, nil},
		{"没有登记", startstage.DBTarget, nil, map[string]string{"PLAT_DB_TARGET": "", "PLAT_DB_MARK": ""}},
		{"登记不符", startstage.DBTarget, nil, map[string]string{"PLAT_DB_TARGET": addr + "/hrm_stage_lib2"}},
		{"连接串不能解析", startstage.DBTarget, nil, map[string]string{"PLAT_DSN": strings.Replace(dsn, addr, addr+"x", 1)}},
		{"端口没有数据库", startstage.DBConnect, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) { s.fail(t, c) })
	}
}

// stageDatabase 新建独立的库和账号，标记与部署时相同，结束后删除，返回正确配置。
func stageDatabase(t *testing.T) startSite {
	t.Helper()
	raw := os.Getenv("PLAT_TEST_DSN")
	// 没有测试库时跳过，不能用开发库代替。
	if raw == "" {
		t.Skip("需要本机 plat_test")
	}
	base, err := url.Parse(raw)
	require.True(t, err == nil && base.Hostname() == "127.0.0.1" && base.Path == "/plat_test", "不是本机测试库")
	admin, err := sql.Open("postgres", raw)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close()) })
	return stageSite(t, admin, base.Host)
}

// stageSite 用测试实例的管理账号建库建号，并登记清理。
func stageSite(t *testing.T, admin *sql.DB, host string) startSite {
	t.Helper()
	tail, password := strings.ToLower(rand.Text()), rand.Text()
	user, name := "stage_app_"+tail, "stage_lib_"+tail
	// 名称由本例随机生成，只含小写字母、数字和下划线。
	stageExec(t, admin, "CREATE ROLE "+user+" LOGIN NOSUPERUSER PASSWORD "+pq.QuoteLiteral(password))
	t.Cleanup(func() { stageExec(t, admin, "DROP ROLE "+user) })
	stageExec(t, admin, "CREATE DATABASE "+name+" OWNER "+user+" TEMPLATE template0")
	t.Cleanup(func() { stageExec(t, admin, "DROP DATABASE "+name+" WITH (FORCE)") })
	stageExec(t, admin, "ALTER DATABASE "+name+" SET plat.mark = 'trial'")
	return startSite{bin: buildCLIBinary(t), secrets: []string{password, host, user, name},
		env: map[string]string{"PLAT_DSN": startDSN(user, password, host, name), "PLAT_DB_TARGET": host + "/" + name,
			"PLAT_DB_MARK": "trial", "PLAT_WORKSPACE": "1", "VITE_AES_KEY": rand.Text()[:16]}}
}

// stageExec 以测试实例的管理账号执行一条语句，清理阶段也能使用。
func stageExec(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	_, err := db.ExecContext(context.Background(), query)
	require.NoError(t, err)
}

// stageTables 在独立库里建表，让启动能走到监听一步。
func stageTables(t *testing.T, s startSite) {
	t.Helper()
	raw, err := sql.Open("postgres", s.env["PLAT_DSN"])
	require.NoError(t, err)
	defer func() { require.NoError(t, raw.Close()) }()
	stageExec(t, raw, "CREATE EXTENSION btree_gist WITH SCHEMA public")
	require.NoError(t, prepareInSchema(t.Context(), raw, "public"))
}

// TestDatabaseStageProcess 连上数据库以后的失败，每个代号用真实二进制走一次。
func TestDatabaseStageProcess(t *testing.T) {
	s := stageDatabase(t)
	s.failConnect(t)
	// 建好表以后才能走到代理和监听两步。
	stageTables(t, s)
	s.failListen(t)
}

// failConnect 库里还没有表时的失败：连接、标记、连接数、配置和运维命令。
func (s startSite) failConnect(t *testing.T) {
	t.Helper()
	dsn := s.env["PLAT_DSN"]
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	name := strings.TrimPrefix(u.Path, "/")
	wrong := startDSN(u.User.Username(), rand.Text(), u.Host, name)
	// 每例只改一项，其余配置都正确。
	for _, c := range []startCase{
		{"口令不对", startstage.DBConnect, nil, map[string]string{"PLAT_DSN": wrong}},
		{"库不存在", startstage.DBConnect, nil, map[string]string{"PLAT_DSN": strings.Replace(dsn, name, name+"_x", 1), "PLAT_DB_TARGET": u.Host + "/" + name + "_x"}},
		{"标记不同", startstage.DBMark, nil, map[string]string{"PLAT_DB_MARK": "production"}},
		{"连接数写错", startstage.DBPool, nil, map[string]string{"PLAT_DB_MAX_OPEN_CONNS": "0"}},
		{"没有传输密钥", startstage.Config, nil, map[string]string{"VITE_AES_KEY": ""}},
		{"模式冲突", startstage.Mode, nil, map[string]string{"PLAT_DIRECTORY_ONLY": "1"}},
		{"库里没有表", startstage.DBSeed, nil, nil},
		{"运维命令没有办成", startstage.Command, []string{"recover-admin"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) { s.fail(t, c) })
	}
}

// failListen 数据库已经就绪时的失败：代理网段和监听地址。
func (s startSite) failListen(t *testing.T) {
	t.Helper()
	// 先占住一个端口，用来触发端口冲突。
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { require.NoError(t, busy.Close()) }()
	for _, c := range []startCase{
		{"代理网段写错", startstage.Proxy, nil, map[string]string{"PLAT_TRUSTED_PROXY": "0.0.0.0/0"}},
		{"监听地址写错", startstage.Listen, nil, map[string]string{"PLAT_LISTEN_ADDR": "gateway:7788"}},
		{"端口被占用", startstage.Listen, nil, map[string]string{"PLAT_LISTEN_ADDR": busy.Addr().String()}},
	} {
		t.Run(c.name, func(t *testing.T) { s.fail(t, c) })
	}
}
