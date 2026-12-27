// 旧协议夹具的停权准备数据必须与真实处理器同口径，处理器改字段时这里先失败。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// writeFixtureCut 按真实处理器的字段口径模拟外部停权成功，只写停权结果本身。
// 账号代次和来源结束由处理器按 access_link 完成，独立直授场景没有来源可结束。
func (a *closing0017) writeFixtureCut(t *testing.T, cut *ent.HcmPerExitCurrent, task *ent.HcmPerDelivery, at time.Time) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPerExitCurrent.UpdateOne(cut).SetCutAt(at).AddVersion(1).ExecX(ctx)
	db.HcmPerDelivery.UpdateOne(task).SetState("SUCCESS").SetAttempt(1).
		SetReceiptKey(fmt.Sprintf("exit-cut-%d", task.ID)).
		SetReceiptRef(fmt.Sprintf("exit-cut-%d-%d", cut.EmploymentID, cut.CutoffEpoch)).
		AddVersion(1).ExecX(ctx)
}

// TestPERExitCutFixtureParity 同一离职单由真实处理器停权后，cut_at、回执、尝试次数、版本和账号代次与夹具口径逐项一致。
func TestPERExitCutFixtureParity(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	at := a.cutClock52(t)
	ensure(t, a.runCut(t, task))
	a.assertCutParity52(t, cut, task, at)
}

// cutClock52 取同一注入时钟下的锁内时刻，处理器只会晚几毫秒。
func (a *exitCut52) cutClock52(t *testing.T) time.Time {
	t.Helper()
	tx, err := a.db.Client.Tx(a.ctx)
	ensure(t, err)
	at, err := roles.CurrentTime(a.ctx, tx, 1)
	ensure(t, err)
	ensure(t, tx.Rollback())
	return at
}

// assertCutParity52 逐项核对处理器写出的实际时刻、回执、版本和账号来源。
func (a *exitCut52) assertCutParity52(t *testing.T, cut *ent.HcmPerExitCurrent, task *ent.HcmPerDelivery, at time.Time) {
	t.Helper()
	now := a.db.Client.HcmPerExitCurrent.GetX(a.ctx, cut.ID)
	done := a.db.Client.HcmPerDelivery.GetX(a.ctx, task.ID)
	// 实际时刻不能退回成旧指令或截止时刻。
	require.NotNil(t, now.CutAt)
	require.WithinDuration(t, at, *now.CutAt, 10*time.Second)
	require.False(t, now.CutAt.Before(task.NextAt))
	// 回执串、尝试次数和两边版本按同一口径推进一次。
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
