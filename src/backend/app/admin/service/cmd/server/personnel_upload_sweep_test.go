// 正式暂存任务收到停机信号时须取消在途查询，并在归还事务和文件锁后返回。
package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPersonnelUploadSweepStop 在清扫任务已经取得分块互斥时取消服务。
func TestPersonnelUploadSweepStop(t *testing.T) {
	db := freshDB(t)
	require.NoError(t, db.Prepare(t.Context()))
	enablePersonnelWrites(t)
	t.Setenv("PLAT_PER_KEYS_FILE", wireKeyFile(t, "TEMP"))
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	entered, exited := make(chan struct{}), make(chan struct{})
	waitSweepCancel(db.Client, entered, exited)
	stop, running := startPersonnelUploadSweep(db.Client)
	require.True(t, running)
	// 先确认定时任务确实进入首轮，避免未启动也通过。
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		stop()
		t.Fatal("暂存清扫未取得任务锁查询资格")
	}
	stopSweepWithin(t, stop, exited)
}

// waitSweepCancel 只阻塞首轮任务定位查询，收到取消立刻交还事务。
func waitSweepCancel(db *ent.Client, entered, exited chan struct{}) {
	db.HcmExecution.Intercept(ent.InterceptFunc(func(ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, _ ent.Query) (ent.Value, error) {
			close(entered)
			<-ctx.Done()
			close(exited)
			return nil, ctx.Err()
		})
	}))
}

// stopSweepWithin 停止返回时查询必须已经退出，且同一企业的分块删除锁可再次获得。
func stopSweepWithin(t *testing.T, stop func(), exited <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { stop(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("停机仍等待清扫预算耗尽")
	}
	// 不能先返回停止成功再异步退出任务。
	select {
	case <-exited:
	default:
		t.Fatal("任务未退出就返回")
	}
	require.NoError(t, perstore.WithMaterialParts(ctx, 1, func(context.Context) error { return nil }))
}
