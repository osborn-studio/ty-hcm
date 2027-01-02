// 连库用例在本机测试实例里新建独立的库和账号，按部署的写法设置，结束后全部删除。
package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	// 假端口用来确认没有发起连接。
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	// 测试自己的管理连接只用来建库和删库。
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// site 模拟一台部署机，库、登录账号和停用账号都是临时的。
type site struct {
	admin    *sql.DB  // 测试实例的管理连接
	base     *url.URL // 测试实例地址
	user     string   // 安装账号，没有超级权限
	password string   // 安装账号口令
	retired  string   // 占位的停用账号
}

// newSite 建立安装账号和停用账号，写法与部署时的初始化脚本相同。
func newSite(t *testing.T) *site {
	t.Helper()
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("未提供专用测试库")
	}
	u, err := url.Parse(raw)
	require.True(t, err == nil && u.Hostname() == "127.0.0.1" && u.Path == "/plat_test", "不是本机测试库")
	db, err := sql.Open("postgres", raw)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	// 名称带随机后缀，不会碰到别人的账号。
	tail := strings.ToLower(rand.Text())
	s := &site{admin: db, base: u, user: "app_" + tail, password: rand.Text(), retired: "retired_" + tail}
	s.roles(t)
	return s
}

// roles 账号属于整个实例，用完必须删除。
func (s *site) roles(t *testing.T) {
	t.Helper()
	s.exec(t, "CREATE ROLE "+s.user+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD "+pq.QuoteLiteral(s.password))
	t.Cleanup(func() { s.exec(t, "DROP ROLE "+s.user) })
	s.exec(t, "CREATE ROLE "+s.retired+" NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE")
	t.Cleanup(func() { s.exec(t, "DROP ROLE "+s.retired) })
}

// exec 名称都由本例随机生成，只含小写字母、数字和下划线。
func (s *site) exec(t *testing.T, query string) {
	t.Helper()
	_, err := s.admin.ExecContext(context.Background(), query)
	require.NoError(t, err)
}

// database 新建一个登记用的空库，模式、扩展和标记与部署时相同。
func (s *site) database(t *testing.T) string {
	t.Helper()
	name := "hrm_permit_" + strings.ToLower(rand.Text())
	s.exec(t, "CREATE DATABASE "+name+" OWNER "+s.user+" TEMPLATE template0 ENCODING 'UTF8'")
	t.Cleanup(func() { s.exec(t, "DROP DATABASE "+name+" WITH (FORCE)") })
	s.exec(t, "REVOKE ALL ON DATABASE "+name+" FROM PUBLIC")
	s.exec(t, "ALTER DATABASE "+name+" SET search_path = hrm, public")
	s.exec(t, "ALTER DATABASE "+name+" SET plat.mark = 'trial'")
	// 扩展和模式要进入新库才能建立。
	u := *s.base
	u.Path = "/" + name
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	_, err = db.ExecContext(t.Context(), "CREATE EXTENSION btree_gist WITH SCHEMA public; CREATE SCHEMA hrm AUTHORIZATION "+s.user)
	require.NoError(t, err)
	return name
}

// register 把连接目标切到指定的库，与部署机的环境变量一致。
func (s *site) register(t *testing.T, name string) {
	t.Helper()
	u := url.URL{Scheme: "postgres", User: url.UserPassword(s.user, s.password), Host: s.base.Host, Path: "/" + name, RawQuery: "sslmode=disable"}
	t.Setenv("PLAT_DSN", u.String())
	t.Setenv("PLAT_DB_TARGET", s.base.Host+"/"+name)
	t.Setenv("PLAT_DB_MARK", "trial")
}

// secrets 是任何输出都不能出现的内容。
func (s *site) secrets() []string {
	password, _ := s.base.User.Password()
	return []string{s.password, password, s.base.Host, "postgres://"}
}

// run 用正式的打开函数执行命令，成功和失败都不能透露连接信息。
func (s *site) run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out, tip bytes.Buffer
	c := command{in: strings.NewReader(""), out: &out, tip: &tip, env: os.Getenv, open: localdb.Open, isolated: localdb.OpenTest}
	err := c.run(t.Context(), args)
	text := out.String() + tip.String()
	if err != nil {
		text += err.Error()
	}
	requireClean(t, text, s.secrets()...)
	return out.String(), err
}

// records 清点当前登记的库，与演练结果一起交给签发人。
func (s *site) records(t *testing.T, rehearsed string) *signing {
	t.Helper()
	raw, err := s.run(t, "inventory", "-retired", s.retired)
	require.NoError(t, err)
	var m manifest
	require.NoError(t, json.Unmarshal([]byte(raw), &m))
	path, private := newKey(t)
	version := map[string]string{"EMPTY": "0010", "0010": "0011"}[m.Stage]
	// 清单原文直接交给签发，不在测试里改写。
	return &signing{inventory: raw, rehearsal: rehearsed, keyFile: path, private: private, answer: "确认签发 " + m.Database + " " + version + "\n"}
}

// permit 签出许可并放进安装环境，每次换一个新的回执位置。
func (s *site) permit(t *testing.T, rehearsed string) {
	t.Helper()
	batch := s.records(t, rehearsed)
	out, tip, err := batch.run(t)
	require.NoError(t, err)
	requireClean(t, out+tip, append(s.secrets(), privateForms(batch.private)...)...)
	t.Setenv("PLAT_PER_PERMIT", out)
	t.Setenv("PLAT_PER_VERIFY_KEY", base64.StdEncoding.EncodeToString(batch.private.Public().(ed25519.PublicKey)))
}

// prepare 与 provision prepare 走同一个安装入口，返回安装后的结构。
func (s *site) prepare(t *testing.T) (migrations.PERInventory, error) {
	t.Helper()
	t.Setenv("PLAT_PER_RECEIPT", filepath.Join(t.TempDir(), "receipt.json"))
	db, err := localdb.Open(t.Context(), os.Getenv("PLAT_DSN"))
	require.NoError(t, err)
	defer db.Close()
	failed := db.Prepare(t.Context())
	got, err := db.PERInventory(t.Context())
	require.NoError(t, err)
	return got, failed
}

// TestDatabasePermitFlow 从空模式走完清点、演练、签发和两次安装，最后是 0011。
func TestDatabasePermitFlow(t *testing.T) {
	s := newSite(t)
	s.register(t, s.database(t))
	rehearsed, err := s.run(t, "rehearse")
	require.NoError(t, err)
	for _, version := range []string{"0010", "0011"} {
		s.permit(t, rehearsed)
		got, err := s.prepare(t)
		require.NoError(t, err, version)
		require.Equal(t, version, got.Stage)
		// 同一份许可不能再用一次。
		_, err = s.prepare(t)
		require.Error(t, err)
	}
	got, err := s.prepare(t)
	require.Error(t, err)
	require.Equal(t, migrations.PERGuardFingerprint(), got.Fingerprint)
	// 装完以后清点仍可用，但不能再签。
	done := s.records(t, rehearsed)
	done.requireRefused(t, "已经装完")
}

// TestDatabasePermitOther 只换库名，同一份许可就被拒绝，那个库仍是空的。
func TestDatabasePermitOther(t *testing.T) {
	s := newSite(t)
	first, second := s.database(t), s.database(t)
	s.register(t, first)
	rehearsed, err := s.run(t, "rehearse")
	require.NoError(t, err)
	s.permit(t, rehearsed)
	s.register(t, second)
	got, err := s.prepare(t)
	require.Error(t, err)
	require.Equal(t, "EMPTY", got.Stage)
	// 换回原来的库就能装，说明刚才只因为库名不同才被拒绝。
	s.register(t, first)
	got, err = s.prepare(t)
	require.NoError(t, err)
	require.Equal(t, "0010", got.Stage)
}

// TestDatabasePermitReadOnly 整个库设为只读时清点照样成功，说明它不写任何东西。
func TestDatabasePermitReadOnly(t *testing.T) {
	s := newSite(t)
	name := s.database(t)
	s.register(t, name)
	s.exec(t, "ALTER DATABASE "+name+" SET default_transaction_read_only = on")
	raw, err := s.run(t, "inventory", "-retired", s.retired)
	require.NoError(t, err)
	var m manifest
	require.NoError(t, json.Unmarshal([]byte(raw), &m))
	// 清单写的是数据库实际读到的值。
	require.Equal(t, [5]string{name, "hrm", s.user, "trial", "EMPTY"}, [5]string{m.Database, m.Schema, m.Installer, m.Mark, m.Stage})
	require.Equal(t, []string{s.retired}, m.Retired)
	// 停用账号不存在、能登录或就是安装账号时，不出清单。
	for _, retired := range []string{"missing_role", s.user, s.retired + ",missing_role"} {
		out, err := s.run(t, "inventory", "-retired", retired)
		require.ErrorIs(t, err, errFence, retired)
		require.Empty(t, out)
	}
}

// TestPermitTarget 清点只连登记过的库，演练拒绝部署地址，都不透露连接信息。
func TestPermitTarget(t *testing.T) {
	addr, count := countDials(t)
	secret := rand.Text()
	raw := "postgres://hrm_app:" + secret + "@" + addr + "/hrm_trial?sslmode=disable"
	s := &site{base: &url.URL{Host: addr, User: url.UserPassword("hrm_app", secret)}, password: secret}
	t.Setenv("PLAT_DSN", raw)
	t.Setenv("PLAT_TEST_DSN", raw)
	// 没有登记、只登记一项或库名不同，都不能碰到目标。
	for _, v := range [][2]string{{"", ""}, {addr + "/hrm_trial", ""}, {"", "trial"}, {addr + "/hrm_other", "trial"}} {
		t.Setenv("PLAT_DB_TARGET", v[0])
		t.Setenv("PLAT_DB_MARK", v[1])
		for _, args := range [][]string{{"inventory", "-retired", "hrm_retired"}, {"rehearse"}} {
			_, err := s.run(t, args...)
			require.Error(t, err)
			require.Zero(t, count.Load())
		}
	}
	checkRegistered(t, s, count)
}

// checkRegistered 登记正确时清点才发起连接，演练仍然不碰部署地址。
func checkRegistered(t *testing.T, s *site, count *atomic.Int32) {
	t.Helper()
	t.Setenv("PLAT_DB_TARGET", s.base.Host+"/hrm_trial")
	t.Setenv("PLAT_DB_MARK", "trial")
	_, err := s.run(t, "rehearse")
	require.Error(t, err)
	require.Zero(t, count.Load())
	// 假端口不是数据库，连接以后仍然失败。
	_, err = s.run(t, "inventory", "-retired", "hrm_retired")
	require.Error(t, err)
	require.Positive(t, count.Load())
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
