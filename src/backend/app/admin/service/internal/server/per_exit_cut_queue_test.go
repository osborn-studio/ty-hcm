// 后台到期领取重验租约，确定无从办理的指令转人工，不能占住后续批次。
package server_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	cmd "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/directory"
)

// TestPERExitCutLease 锁内不能抢占活租约，到期后允许接手同键且保留原尝试计数。
func TestPERExitCutLease(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	db := a.db.Client
	task.Update().SetAttempt(1).SetLeaseUntil(task.NextAt.Add(24 * time.Hour)).AddVersion(1).ExecX(a.ctx)
	require.Error(t, a.runCut(t, task))
	a.notRevoked(t)
	// 已过租期且没有任何回执可由下一轮接管。
	task.Update().SetLeaseUntil(task.NextAt).AddVersion(1).ExecX(a.ctx)
	n, err := directory.RunDueExitCuts(a.ctx, db, task.NextAt)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	done := db.HcmPerDelivery.GetX(a.ctx, task.ID)
	require.Nil(t, done.LeaseUntil)
	require.EqualValues(t, 2, done.Attempt)
	require.Equal(t, "SUCCESS", done.State)
	require.NotNil(t, db.HcmPerExitCurrent.GetX(a.ctx, cut.ID).CutAt)
}

// TestPERExitCutManual 一整批缺原单修订的异常指令转人工，下一轮可处理后发的正常意图。
func TestPERExitCutManual(t *testing.T) {
	a := newExitCut52(t)
	a.invalidCutBatch(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	n, err := directory.RunDueExitCuts(a.ctx, a.db.Client, task.NextAt)
	require.Error(t, err)
	require.Zero(t, n)
	require.Equal(t, 100, a.db.Client.HcmPerDelivery.Query().Where(d.Kind("EXIT_CUT"), d.State("MANUAL"), d.ReceiptKeyIsNil()).CountX(a.ctx))
	// 后发的真实任务不再被同一批坏件遮挡。
	n, err = directory.RunDueExitCuts(a.ctx, a.db.Client, task.NextAt)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	a.cutDone(t, cut, task)
}

// invalidCutBatch 以已有同账命令构造缺少修订的异常历史意图。
func (a *exitCut52) invalidCutBatch(t *testing.T) {
	t.Helper()
	db := a.db.Client
	id := db.HcmCommand.Query().Where(cmd.BookID(a.book.ID)).FirstIDX(a.ctx)
	rows := make([]*ent.HcmPerDeliveryCreate, 100)
	for i := range rows {
		rows[i] = db.HcmPerDelivery.Create().SetTenantID(a.job.TenantID).SetBookID(a.book.ID).SetCommandID(id).
			SetKind("EXIT_CUT").SetInstructionKey(fmt.Sprintf("broken-%d", i)).SetState("PENDING").
			SetPayloadDigest("invalid").SetTargetRef(fmt.Sprint(a.job.ID)).SetNextAt(time.Now())
	}
	db.HcmPerDelivery.CreateBulk(rows...).ExecX(a.ctx)
}

// TestPERExitCutRotation 首批持续写错时后续健康任务仍须执行，绕回后继续重试原失败项。
func TestPERExitCutRotation(t *testing.T) {
	a := newExitCut52(t)
	a.invalidCutBatch(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	broken := errors.New("合成首批写入失败")
	failManualReceipt(a.db.Client, broken)
	a.checkBrokenBatch(t, task, broken)
	// 下一页只有真实离职意图，回执和权限必须同时提交。
	n, err := directory.RunDueExitCuts(a.ctx, a.db.Client, task.NextAt)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	a.cutDone(t, cut, task)
	a.checkBrokenBatch(t, task, broken)
}

// failManualReceipt 仅拒绝前置异常意图的转人工写入，保留后续真实业务事务。
func failManualReceipt(db *ent.Client, broken error) {
	db.HcmPerDelivery.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if state, _ := m.(*ent.HcmPerDeliveryMutation).State(); state == "MANUAL" {
				return nil, broken
			}
			return next.Mutate(ctx, m)
		})
	})
}

// checkBrokenBatch 失败仍如实上报，所有失败项保留原版本和待办状态，未写回执。
func (a *exitCut52) checkBrokenBatch(t *testing.T, task *ent.HcmPerDelivery, broken error) {
	t.Helper()
	n, err := directory.RunDueExitCuts(a.ctx, a.db.Client, task.NextAt)
	require.ErrorIs(t, err, broken)
	require.Zero(t, n)
	count := a.db.Client.HcmPerDelivery.Query().Where(d.Kind("EXIT_CUT"), d.IDLT(task.ID), d.State("PENDING"),
		d.Version(1), d.Attempt(0), d.ReceiptKeyIsNil(), d.ReceiptRefIsNil(), d.LeaseUntilIsNil()).CountX(a.ctx)
	require.Equal(t, 100, count)
}
