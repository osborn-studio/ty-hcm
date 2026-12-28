//go:build perlive && darwin

// 沿用原始服务进程及恢复工具，把单例合成夹具移交给同版本程序。
package server_test

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// guard0070 在调用任何原有数据库夹具前检查两个地址和进程限制。
func guard0070(t *testing.T) {
	t.Helper()
	root := os.Getenv("PER_LAB_DATA")
	if !regexp.MustCompile(`^/private/tmp/per756044-0070\.[A-Za-z0-9]{8}/db$`).MatchString(root) ||
		os.Getenv("PER_LAB_BIN") != filepath.Join(filepath.Dir(root), "admin") || os.Getenv("PLAT_DIRECTORY_PORT") != "55530" {
		t.Fatal("仅允许本轮独立目录、二进制及服务端口")
	}
	t.Setenv("PER_LAB_QUIET", "1")
	// 两个连接须在专用库之间严格分工，禁止同名库或额外的连接选项。
	for key, db := range map[string]string{"PLAT_TEST_DSN": "plat_test", "PLAT_DSN": "plat_dev"} {
		u, err := url.Parse(os.Getenv(key))
		if err != nil || u.Scheme != "postgres" || u.Host != "127.0.0.1:55529" || u.Path != "/"+db || u.User == nil || u.User.Username() != "perlab" || u.RawQuery != "sslmode=disable" {
			t.Fatal("隔离库地址或角色不匹配")
		}
	}
	checkedDB0070(t, "PLAT_TEST_DSN")
	checkedDB0070(t, "PLAT_DSN")
}

// checkedDB0070 连接后复核本轮数据库目录及角色，拒绝外部集群。
func checkedDB0070(t *testing.T, key string) *sql.DB {
	t.Helper()
	db, err := sql.Open("postgres", os.Getenv(key))
	ensure(t, err)
	t.Cleanup(func() { ensure(t, db.Close()) })
	var ok bool
	const q = "SELECT current_setting('data_directory')=$1 AND current_user='perlab' AND inet_server_port()=55529"
	ensure(t, db.QueryRowContext(t.Context(), q, os.Getenv("PER_LAB_DATA")).Scan(&ok))
	if !ok {
		t.Fatal("数据库进程不属于本轮")
	}
	return db
}

// copy0070 只恢复 OpenTest 的唯一独立模式，不运行持久环境升级或清除其他对象。
func copy0070(t *testing.T, f *fixture) {
	t.Helper()
	source := checkedDB0070(t, "PLAT_TEST_DSN")
	var name string
	const q = "SELECT (SELECT nspname FROM pg_namespace WHERE nspname ~ '^plat_[a-z2-7]{26}$')"
	ensure(t, source.QueryRowContext(t.Context(), q).Scan(&name))
	target := checkedDB0070(t, "PLAT_DSN")
	archive := perRestoreDump(t, os.Getenv("PLAT_TEST_DSN"), name)
	perRestoreApply(t, os.Getenv("PLAT_DSN"), archive)
	// 只改变本轮合成角色在本轮空库中的默认模式。
	_, err := target.ExecContext(t.Context(), "ALTER ROLE perlab IN DATABASE plat_dev SET search_path TO "+pq.QuoteIdentifier(name)+",public")
	ensure(t, err)
	f.db, err = localdb.Open(t.Context(), os.Getenv("PLAT_DSN"))
	ensure(t, err)
	t.Cleanup(f.db.Close)
}

// live0070 以进程实际监听地址建立会话，原库和会话均不复用。
func live0070(t *testing.T, f *fixture, login object) acceptanceClient {
	t.Helper()
	copy0070(t, f)
	// 未配置核准提案时采用显式空集合，避免把不存在的文件传给正式进程。
	directFile(t, f, []object{}...)
	grantDocument(t, []object{}...)
	rows := keyRows0034(t, "TEMP", "ASSET", "PHONE", "ID", "NAME", "CARD", "REASON", "READING", "PROFILE", "OFFER", "EXEMPT_REASON", "SALARY", "DECISION_REASON", "REPORT")
	defer clear(rows)
	perLabWire(t, f, formalKeyFile0037(t, rows))
	f.token = ""
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	lab := f.http.(*perLabService)
	user := *f
	user.token = ""
	return acceptanceClient{url: "http://" + lab.addr, token: user.call(t, "login", login, 200)["access_token"].(string)}
}

// swagger0070 用生成文件的实际路径发请求，逐一比对描述符和声明消息。
func swagger0070(t *testing.T) []perRouteRow {
	t.Helper()
	root := perRoutesRoot(t)
	all := perRoutesOpenAPI(t, root)
	perRouteDiff(t, "原服务", perRoutesContract(), all)
	for service, actions := range actions66() {
		expected := added66(t, service, actions)
		got := perServiceOpenAPI(t, root, service, perRoutesIndex(expected))
		perRouteDiff(t, service, expected, got)
		all = append(all, got...)
	}
	if len(perRoutesIndex(all)) != len(all) || len(all) != perRoutesTotal+len(allAdded66(t)) {
		t.Fatal("人员接口缺失或重复")
	}
	return all
}
