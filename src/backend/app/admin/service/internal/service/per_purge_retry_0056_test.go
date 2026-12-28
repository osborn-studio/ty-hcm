// 到期封闭后的清除失败必须保持拒读，下一轮只按原代次续办。
package service

import (
	"context"
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0056ScheduledRetry 首次清除事务失败后保留封闭，重试完成同一回执。
func TestPER0056ScheduledRetry(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	updates := failSecondSecretUpdate(f)
	// 首轮失败后保持封闭，第二轮只续办原清除意图。
	if _, err := f.runDue56(t); err == nil {
		t.Fatal("清除故障未返回")
	}
	if got := f.row56().EraseState; got != "SEALED" {
		t.Fatal("失败后未保持封闭", got)
	}
	if _, err := f.runDue56(t); err != nil {
		t.Fatal("封闭后的重试失败", err)
	}
	f.assertPurged56(t)
	if *updates != 3 || f.row56().EraseEpoch != 1 {
		t.Fatal("重试没有沿用原清除代次", *updates)
	}
}

// failSecondSecretUpdate 只让封闭后的第一次资料更新失败，封闭事务保持原行为。
func failSecondSecretUpdate(f *dueFixture56) *int {
	updates := new(int)
	f.db.HcmPerSecret.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if m.Op() == ent.OpUpdate {
				*updates = *updates + 1
				if *updates == 2 {
					return nil, errors.New("合成清除故障")
				}
			}
			return next.Mutate(ctx, m)
		})
	})
	return updates
}
