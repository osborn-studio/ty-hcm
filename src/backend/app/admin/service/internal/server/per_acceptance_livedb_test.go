//go:build perlive && linux

// 本文件仅在专用 Linux 隔离机上准备人员验收数据库。
package server_test

import (
	"crypto/rand"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	// 测试夹具仅使用标准测试入口和显式隔离依赖。
	"testing"

	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// perLabDB 校验本轮专用集群，并在保留的随机空模式中初始化合成库。
func perLabDB(t *testing.T) *localdb.Database {
	t.Helper()
	raw := perLabDSN(t)
	base, err := sql.Open("postgres", raw)
	ensure(t, err)
	t.Cleanup(func() { _ = base.Close() })
	perLabVerifyCluster(t, base)
	// 同一测试的上一套专用服务先退出，再创建本轮随机模式。
	perLabStopPrevious(t)
	name := "per_" + strings.ToLower(rand.Text())
	perLabPrepareSchema(t, base, name)
	// 业务连接沿用核准地址，并显式执行空模式初始化。
	db, err := localdb.Open(t.Context(), raw)
	ensure(t, err)
	t.Cleanup(db.Close)
	ensure(t, db.Prepare(t.Context()))
	return db
}

// perLabStopPrevious 仅停止并注销当前测试拥有的上一轮独立服务。
func perLabStopPrevious(t *testing.T) {
	t.Helper()
	perLabRegistry.Range(func(key, value any) bool {
		lab, ok := value.(*perLabService)
		// 测试指针不同或类型不符的注册项均保持原样。
		if !ok || lab.t != t {
			return true
		}
		// 先结束本实例进程组，再按原值条件删除对应注册。
		lab.stop(t)
		perLabRegistry.CompareAndDelete(key, value)
		return true
	})
}

// perLabDSN 只接受 perlab 非空密码及无额外参数的固定回环开发库地址。
func perLabDSN(t *testing.T) string {
	t.Helper()
	raw := os.Getenv("PLAT_DSN")
	// 显式轮次和空测试库变量共同防止误入普通测试装配。
	if os.Getenv("PER_LAB_RUN") != "126275" || os.Getenv("PLAT_TEST_DSN") != "" {
		t.Fatal("人员独立库装配标识或变量隔离不符")
	}
	u, err := url.Parse(raw)
	valid := err == nil && u.Scheme == "postgres" && u.Host == "127.0.0.1:45489"
	valid = valid && u.Path == "/plat_dev" && u.RawQuery == "sslmode=disable"
	// 角色必须固定，透明路径和其他 URL 部分均不属于核准目标。
	if !valid || !perLabCredentials(u.User) || u.Opaque != "" || u.RawPath != "" || u.Fragment != "" {
		t.Fatal("PLAT_DSN 不是本轮核准的 plat_dev 回环地址或角色凭据")
	}
	return raw
}

// perLabCredentials 只校验固定角色和非空密码，不输出凭据内容。
func perLabCredentials(user *url.Userinfo) bool {
	if user == nil || user.Username() != "perlab" {
		return false
	}
	password, ok := user.Password()
	return ok && password != ""
}

// perLabVerifyCluster 以数据库自报信息核对数据目录、库名、角色和公共模式。
func perLabVerifyCluster(t *testing.T, db *sql.DB) {
	t.Helper()
	want := os.Getenv("PER_LAB_DATA")
	const prefix = "/dev/shm/per126275-0023."
	var directory, database, user string
	err := db.QueryRowContext(t.Context(), "SELECT current_setting('data_directory'),current_database(),current_user").Scan(&directory, &database, &user)
	ensure(t, err)
	// 实际目录必须与绝对环境值一致，并位于本轮内存集群前缀下。
	if !filepath.IsAbs(want) || !filepath.IsAbs(directory) || filepath.Clean(directory) != filepath.Clean(want) || !strings.HasPrefix(filepath.Clean(directory), prefix) {
		t.Fatal("数据库数据目录与本轮专用目录不符")
	}
	if database != "plat_dev" || user != "perlab" || !strings.HasPrefix(filepath.Clean(want), prefix) {
		t.Fatal("数据库名称、角色或环境目录前缀不符")
	}
	var empty bool
	ensure(t, db.QueryRowContext(t.Context(), "SELECT NOT EXISTS (SELECT 1 FROM pg_tables WHERE schemaname='public')").Scan(&empty))
	if !empty {
		t.Fatal("public 模式不得含有业务表")
	}
}

// perLabPrepareSchema 创建随机模式、固定新连接搜索路径并复核模式为空。
func perLabPrepareSchema(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	quoted := pq.QuoteIdentifier(name)
	_, err := db.ExecContext(t.Context(), "CREATE SCHEMA "+quoted)
	ensure(t, err)
	// 标识符由加密随机源生成并经 pq 引用，角色和库名使用固定白名单值。
	_, err = db.ExecContext(t.Context(), "ALTER ROLE perlab IN DATABASE plat_dev SET search_path TO "+quoted+",public")
	ensure(t, err)
	var empty bool
	query := "SELECT NOT EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=$1)"
	ensure(t, db.QueryRowContext(t.Context(), query, name).Scan(&empty))
	if !empty {
		t.Fatal("新建随机模式不是空模式")
	}
}
