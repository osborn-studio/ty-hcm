// 启动各步骤的代号，在本进程内直接走正式函数，标为 Database 的用例才连接测试库。
package main

import (
	"net"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/startstage"
)

// requireStage 启动必须失败，并且代号与预期相同。
func requireStage(t *testing.T, want startstage.Stage, err error) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, want, startstage.Of(err))
}

// TestStageCommand 命令写错，或登记部署库后误用本机引导，都归为 COMMAND。
func TestStageCommand(t *testing.T) {
	t.Setenv("PLAT_DSN", "")
	t.Setenv("PLAT_DB_MARK", "")
	t.Setenv("PLAT_DB_TARGET", "db:5432/hrm_trial")
	requireStage(t, startstage.Command, run(t.Context(), []string{"setup"}))
	requireStage(t, startstage.Command, run(t.Context(), []string{"init-local"}))
	// 已经连上数据库的运维命令没有办成时也归为 COMMAND。
	db := &localdb.Database{Client: ent.NewClient()}
	t.Setenv("PLAT_RECOVERY_UNTIL", "")
	requireStage(t, startstage.Command, runWithDB(t.Context(), db, []string{"recover-admin"}, false))
}

// TestStageStart 传输密钥、模式开关和代理网段写错时各有代号。
func TestStageStart(t *testing.T) {
	db := &localdb.Database{Client: ent.NewClient()}
	for _, c := range []struct {
		want startstage.Stage  // 预期代号
		env  map[string]string // 写错的配置
	}{
		{startstage.Config, map[string]string{"VITE_AES_KEY": "short"}},
		{startstage.Mode, map[string]string{"PLAT_DIRECTORY_ONLY": "1", "PLAT_WORKSPACE": "1"}},
		{startstage.Mode, map[string]string{"PLAT_BOOKS": "1"}},
		{startstage.Proxy, map[string]string{"PLAT_TRUSTED_PROXY": "0.0.0.0/0"}},
	} {
		t.Run(string(c.want), func(t *testing.T) {
			freeAddress(t)
			t.Setenv("VITE_AES_KEY", "0123456789abcdef")
			// 其余配置都正确，只改本例要写错的几项。
			for name, value := range c.env {
				t.Setenv(name, value)
			}
			requireStage(t, c.want, serve(db))
		})
	}
}

// TestStageListen 监听地址写错和端口被占用都归为 LISTEN。
func TestStageListen(t *testing.T) {
	db := &localdb.Database{Client: ent.NewClient()}
	addr := freeAddress(t)
	l, err := net.Listen("tcp", addr)
	require.NoError(t, err)
	defer func() { require.NoError(t, l.Close()) }()
	requireStage(t, startstage.Listen, serveHTTP(db, "", directory.WorkspaceMode))
	t.Setenv("PLAT_LISTEN_ADDR", "gateway:7788")
	requireStage(t, startstage.Listen, serveHTTP(db, "", directory.WorkspaceMode))
}

// TestDatabaseStageSeed 库里还没有表时，补齐权限点会失败，代号要指向库结构。
func TestDatabaseStageSeed(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	// 没有测试库时跳过，不能用开发库代替。
	if raw == "" {
		t.Skip("需要本机 plat_test")
	}
	db, err := localdb.OpenTest(t.Context(), raw)
	require.NoError(t, err)
	defer db.Close()
	freeAddress(t)
	t.Setenv("PLAT_DIRECTORY_ONLY", "")
	t.Setenv("PLAT_WORKSPACE", "1")
	t.Setenv("VITE_AES_KEY", "0123456789abcdef")
	requireStage(t, startstage.DBSeed, serve(db))
}
