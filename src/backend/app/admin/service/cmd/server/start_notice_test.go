// 后台任务和密钥文件出问题时，日志要说得出是哪一类，但不带连接信息和路径。
package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// captureLog 收下执行期间的全部日志，结束后恢复原来的输出。
func captureLog(t *testing.T, run func()) string {
	t.Helper()
	var out bytes.Buffer
	old := log.Writer()
	log.SetOutput(&out)
	defer log.SetOutput(old)
	run()
	return out.String()
}

// TestRoundFailureHidesTarget 数据库连不上时只写分类和错误类型，不写主机、端口和账号。
func TestRoundFailureHidesTarget(t *testing.T) {
	// 1 号端口没有服务，驱动错误里会带上主机和端口。
	raw, err := sql.Open("postgres", "postgres://round_user:round_secret@127.0.0.1:1/round_db?sslmode=disable")
	require.NoError(t, err)
	db := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, raw)))
	defer func() { _ = db.Close() }()
	// 一种走专号到期，一种走通用的定时任务。
	task := personnelTask{budget: time.Second, code: "ROUND_SAMPLE", run: func(ctx context.Context, _ *ent.Client, _ time.Time) (int, error) {
		return 0, raw.PingContext(ctx)
	}}
	out := captureLog(t, func() {
		entryExpiryRound(t.Context(), db)
		task.round(t.Context(), db)
	})
	require.Contains(t, out, "PER_ENTRY_EXPIRY_FAILED")
	require.Contains(t, out, "ROUND_SAMPLE_FAILED")
	for _, secret := range []string{"127.0.0.1", "round_user", "round_secret", "round_db"} {
		require.NotContains(t, out, secret)
	}
}

// TestRoundCanceledQuiet 退出触发的取消和成功都不写日志。
func TestRoundCanceledQuiet(t *testing.T) {
	out := captureLog(t, func() {
		logRoundFailure("ROUND_SAMPLE", nil)
		logRoundFailure("ROUND_SAMPLE", context.Canceled)
		logRoundFailure("ROUND_SAMPLE", errors.Join(errors.New("收尾"), context.Canceled))
	})
	require.Empty(t, out)
}

// TestKeyFileNotice 登记了密钥文件却不能用时要提示，没有登记时不提示。
func TestKeyFileNotice(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "notice-keys.json")
	require.NoError(t, os.WriteFile(bad, []byte("{"), 0o600))
	// 文件不存在和内容写错都算不能用。
	for _, path := range []string{bad, filepath.Join(t.TempDir(), "missing.json")} {
		t.Setenv("PLAT_PER_KEYS_FILE", path)
		out := captureLog(t, warnPersonnelKeys)
		require.Contains(t, out, "PER_KEYS_REJECTED")
		require.NotContains(t, out, path)
	}
	t.Setenv("PLAT_PER_KEYS_FILE", "")
	require.Empty(t, captureLog(t, warnPersonnelKeys))
}

// TestBusinessFileNotice 登记了业务资料文件却打不开时，启动日志写明是哪一项。没有登记的不提示。
func TestBusinessFileNotice(t *testing.T) {
	for _, name := range businessFiles {
		t.Setenv(name, "")
	}
	require.Empty(t, captureLog(t, warnBusinessFiles))
	// 一份放好，一份没放。
	ready, lost := filepath.Join(t.TempDir(), "ready.json"), filepath.Join(t.TempDir(), "lost.json")
	require.NoError(t, os.WriteFile(ready, []byte("[]"), 0o600))
	t.Setenv("PLAT_GRANT_BASIS_FILE", ready)
	t.Setenv("PLAT_ORG_APPROVAL_FILE", lost)
	out := captureLog(t, warnBusinessFiles)
	require.Contains(t, out, "CONFIG_FILE_MISSING PLAT_ORG_APPROVAL_FILE")
	require.NotContains(t, out, "PLAT_GRANT_BASIS_FILE")
	require.NotContains(t, out, lost)
}
