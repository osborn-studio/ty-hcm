// 旧协议夹具的停权准备数据必须与真实处理器同口径，处理器改字段时这里先失败。
package server_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// fixtureCut 一份外部停权结果及其原始定位。
type fixtureCut struct {
	db   *ent.Client            // 隔离企业库
	ctx  context.Context        // 系统上下文
	cut  *ent.HcmPerExitCurrent // 原离职安排
	task *ent.HcmPerDelivery    // 原停权投递
	at   time.Time              // 实际停权时刻
}

// writeFixtureCut 按真实处理器的字段口径模拟外部停权成功，只写停权结果本身。
// 账号代次和来源结束由处理器按 access_link 完成，独立直授场景没有来源可结束。
func writeFixtureCut(t *testing.T, in fixtureCut) {
	t.Helper()
	in.db.HcmPerExitCurrent.UpdateOne(in.cut).SetCutAt(in.at).AddVersion(1).ExecX(in.ctx)
	in.db.HcmPerDelivery.UpdateOne(in.task).SetState("SUCCESS").SetAttempt(1).
		SetReceiptKey(fmt.Sprintf("exit-cut-%d", in.task.ID)).
		SetReceiptRef(fmt.Sprintf("exit-cut-%d-%d", in.cut.EmploymentID, in.cut.CutoffEpoch)).
		AddVersion(1).ExecX(in.ctx)
}

// TestPERExitCutFixtureParity 同一离职单由真实处理器停权后，cut_at、回执、尝试次数、版本和账号代次与夹具口径逐项一致。
func TestPERExitCutFixtureParity(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	// 取同一注入时钟下的锁内时刻，处理器只会晚几毫秒。
	tx, err := a.db.Client.Tx(a.ctx)
	ensure(t, err)
	at, err := roles.CurrentTime(a.ctx, tx, 1)
	ensure(t, err)
	ensure(t, tx.Rollback())
	ensure(t, a.runCut(t, task))
	assertFixtureCutParity(t, parityCut{a: a, cut: cut, task: task, at: at})
}

// parityCut 真实处理结果与夹具原版本的对照输入。
type parityCut struct {
	a    *exitCut52             // 真实服务与授权来源
	cut  *ent.HcmPerExitCurrent // 原离职版本
	task *ent.HcmPerDelivery    // 原投递版本
	at   time.Time              // 锁内停权时刻
}

// assertFixtureCutParity 逐项核对实际时刻、回执、版本和账号代次。
func assertFixtureCutParity(t *testing.T, in parityCut) {
	t.Helper()
	a, cut, task := in.a, in.cut, in.task
	now := a.db.Client.HcmPerExitCurrent.GetX(a.ctx, cut.ID)
	done := a.db.Client.HcmPerDelivery.GetX(a.ctx, task.ID)
	require.NotNil(t, now.CutAt)
	require.WithinDuration(t, in.at, *now.CutAt, 10*time.Second)
	require.False(t, now.CutAt.Before(task.NextAt))
	assertFixtureCutReceipt(t, in, now, done)
}

// assertFixtureCutReceipt 回执串、尝试次数、版本和账号代次只推进一次。
func assertFixtureCutReceipt(t *testing.T, in parityCut, now *ent.HcmPerExitCurrent, done *ent.HcmPerDelivery) {
	t.Helper()
	a, cut, task := in.a, in.cut, in.task
	require.Equal(t, "SUCCESS", done.State)
	require.Equal(t, int32(1), done.Attempt)
	require.Equal(t, fmt.Sprintf("exit-cut-%d", task.ID), *done.ReceiptKey)
	require.Equal(t, fmt.Sprintf("exit-cut-%d-%d", cut.EmploymentID, cut.CutoffEpoch), *done.ReceiptRef)
	require.Equal(t, cut.Version+1, now.Version)
	require.Equal(t, task.Version+1, done.Version)
	// 有工作来源时账号升代、来源在同一次停权时刻结束。
	require.Equal(t, a.epoch+1, a.db.Client.HcmAccountEpoch.GetX(a.ctx, int64(a.owner.User)).Version)
	require.Equal(t, *now.CutAt, *a.accessLink(t, a.grant.ID, a.job.ID).EndedAt)
}
