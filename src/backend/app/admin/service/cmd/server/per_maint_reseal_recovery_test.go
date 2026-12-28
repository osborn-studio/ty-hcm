// 验证换版与进度一起提交，同号重试只恢复原批次。
package main

import (
	"context"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// failResealEvent 仅阻止一次指定事件写入，空结果表示更新开始事件的进度。
func failResealEvent(s g2State, outcome string) {
	failed := false
	s.f.db.Client.HcmEvent.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			event, ok := m.(*ent.HcmEventMutation)
			if ok && !failed {
				value, _ := event.Outcome()
				// 模拟数据库拒写进度或完成记录。
				if value == outcome {
					failed = true
					return nil, errMaintGate
				}
			}
			return next.Mutate(ctx, m)
		})
	})
}

// assertInterrupted 核对中断后实际提交的件数，失败时不得发成功回执。
func assertInterrupted(t *testing.T, s g2State, changed int) {
	t.Helper()
	out, err := s.call(runKeyReseal, s.resealInput(2), s.f.preparerPwd, s.env)
	if err == nil || out != "" || countRowsVersion(t, s.f, 2) != changed {
		t.Fatalf("中断时换版数或回执异常，应已提交 %d 件", changed)
	}
}

// assertRecovered 两次相同调用都应返回原批的累计数、游标和剩余数。
func assertRecovered(t *testing.T, s g2State, remaining int) {
	t.Helper()
	first := s.resealOnce(t, "reseal-1", 2)
	if first.Resealed != 2 || first.Pending.Inline != 2+remaining || first.Remaining != remaining ||
		first.NextAfterID != s.secrets.oldIDs[2-remaining] || first.Done != (remaining == 0) {
		t.Fatalf("续跑超出原批或未补齐回执：%+v", first)
	}
	// 重放不得再处理下一批或重复登记请求。
	replay := s.resealOnce(t, "reseal-1", 2)
	if replay != first || countRowsVersion(t, s.f, 1) != remaining || countEvents(t, s.f, maintResealAction) != 4-2*remaining {
		t.Fatal("同号回执或库内件数不一致")
	}
}

// TestMaintKeyResealRecoverBatch 第三件不在中断的批次中。
func TestMaintKeyResealRecoverBatch(t *testing.T) {
	s := newG2State(t, "ID", 3)
	saved := corruptSecondSecret(t, s)
	assertInterrupted(t, s, 1)
	restoreSecret(t, s, saved)
	assertRecovered(t, s, 1)
}

// TestMaintKeyResealRecoverCompletion 最后一件已提交但完成事件未写入，仍应恢复原结果。
func TestMaintKeyResealRecoverCompletion(t *testing.T) {
	s := newG2State(t, "ID", 3)
	failResealEvent(s, "COMPLETED")
	assertInterrupted(t, s, 2)
	assertRecovered(t, s, 1)
}

// TestMaintKeyResealRecoverEmpty 先处理一件，余下两件写完后中断，此时已无旧版。
func TestMaintKeyResealRecoverEmpty(t *testing.T) {
	s := newG2State(t, "ID", 3)
	s.resealOnce(t, "first", 1)
	failResealEvent(s, "COMPLETED")
	assertInterrupted(t, s, 3)
	assertRecovered(t, s, 0)
}

// TestMaintKeyResealRecoverProgress 进度无法登记时换版也必须回滚。
func TestMaintKeyResealRecoverProgress(t *testing.T) {
	s := newG2State(t, "ID", 3)
	failResealEvent(s, "")
	assertInterrupted(t, s, 0)
	assertRecovered(t, s, 1)
}
