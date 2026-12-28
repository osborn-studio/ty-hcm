// 停权回执与来源写入失败必须返回错误并保留待处理，不能计为成功或吞掉异常。
package server_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
)

// TestPERExitCutRecordFailure 回执更新失败使整笔回滚，后台入口返回错误且任务仍待处理。
func TestPERExitCutRecordFailure(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	failDeliveryWrite(a.db.Client)
	counts, err := directory.RunDueExitCuts(a.ctx, a.db.Client, task.NextAt)
	require.Error(t, err)
	require.Zero(t, counts)
	require.Nil(t, a.db.Client.HcmPerExitCurrent.GetX(a.ctx, cut.ID).CutAt)
	require.Equal(t, "PENDING", a.db.Client.HcmPerDelivery.GetX(a.ctx, task.ID).State)
	a.notRevoked(t)
}

// failDeliveryWrite 拒绝更新停权回执行，模拟处理器在清退之后收口失败。
func failDeliveryWrite(db *ent.Client) {
	db.HcmPerDelivery.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if m.Op().Is(ent.OpUpdate) {
				return nil, errors.New("合成回执写入失败")
			}
			return next.Mutate(ctx, m)
		})
	})
}

// TestPERExitCutCommitLost 真实提交后驱动失联，不计成功，下一轮只认数据库原回执。
func TestPERExitCutCommitLost(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	var commits atomic.Int32
	loseCutReceipt(a.db.Client, lostPER0010Receipt(&commits))
	n, err := directory.RunDueExitCuts(a.ctx, a.db.Client, task.NextAt)
	require.Error(t, err)
	require.Zero(t, n)
	require.EqualValues(t, 1, commits.Load())
	// 同键重查持久事实，不能把已提交的一次清退改回待办。
	n, err = directory.RunDueExitCuts(a.ctx, a.db.Client, task.NextAt)
	require.NoError(t, err)
	require.Zero(t, n)
	a.cutDone(t, cut, task)
}

// loseCutReceipt 在回执所在的真实事务提交时注入驱动回包故障。
func loseCutReceipt(db *ent.Client, hook ent.CommitHook) {
	db.HcmPerDelivery.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			tx, err := m.(*ent.HcmPerDeliveryMutation).Tx()
			if err != nil {
				return nil, err
			}
			tx.OnCommit(hook)
			return next.Mutate(ctx, m)
		})
	})
}
