// 接着办中断单据的定时任务与其他人事任务共用开关，没有资料仓储时不启动，停机时先取消再等待。
package main

import (
	"context"
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// resumePlatform 用正式注入器装配平台和资料仓储，企业与账套均已初始化。
func resumePlatform(t *testing.T) (*ent.Client, *service.Platform) {
	t.Helper()
	db := freshDB(t)
	require.NoError(t, bootstrap(viewer.NewSystemViewerContext(t.Context()), db))
	t.Setenv("PLAT_PER_KEYS_FILE", wireKeyFile(t, "NOTE"))
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	bundle, err := wireServer(db.Client, rand.Text()[:16], directory.BooksMode)
	require.NoError(t, err)
	return db.Client, bundle.Platform
}

// TestPersonnelEntryResumeGate 开关没有打开，或没有装配平台和资料仓储时都不启动。
func TestPersonnelEntryResumeGate(t *testing.T) {
	db, platform := resumePlatform(t)
	writes := rejectWrites(db)
	enablePersonnelWrites(t)
	for _, p := range []*service.Platform{nil, {}} {
		stop, running := startPersonnelEntryResume(db, p)
		stop()
		require.False(t, running)
	}
	// 只要一项不满足，正式装配好的平台也不启动。
	for key, value := range map[string]string{"PLAT_BOOKS": "0", "PLAT_WORKSPACE": "0", "PLAT_DIRECTORY_ONLY": "1"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			stop, running := startPersonnelEntryResume(db, platform)
			stop()
			require.False(t, running)
		})
	}
	require.Zero(t, writes.Load())
}

// TestPersonnelEntryResumeStop 首轮正在查单据时停机，查询先退出再返回，不等预算用完。
func TestPersonnelEntryResumeStop(t *testing.T) {
	db, platform := resumePlatform(t)
	writes := rejectWrites(db)
	enablePersonnelWrites(t)
	entered, exited := make(chan struct{}), make(chan struct{})
	waitSweepCancel(db, entered, exited)
	stop, running := startPersonnelEntryResume(db, platform)
	require.True(t, running)
	// 先确认首轮已经开始，没有启动也不能算通过。
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		stop()
		t.Fatal("定时任务没有进入首轮")
	}
	stopSweepWithin(t, stop, exited)
	require.Zero(t, writes.Load())
}

// TestPersonnelEntryResumeIdle 没有中断的单据时，一轮只查两次，不写任何内容。
func TestPersonnelEntryResumeIdle(t *testing.T) {
	db, platform := resumePlatform(t)
	writes := rejectWrites(db)
	queries := 0
	db.HcmExecution.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			queries++
			return next.Query(ctx, q)
		})
	}))
	// 空库一轮，到岗合并和改期各查一次。
	n, err := platform.ResumePersonnel(viewer.NewSystemViewerContext(t.Context()), db)
	require.NoError(t, err)
	require.Zero(t, n)
	require.Equal(t, 2, queries)
	require.Zero(t, writes.Load())
	// 间隔一分钟，单轮必须短于间隔，不能叠加。
	require.Equal(t, time.Minute, entryResumeInterval)
	require.Less(t, entryResumeBudget, entryResumeInterval)
}
