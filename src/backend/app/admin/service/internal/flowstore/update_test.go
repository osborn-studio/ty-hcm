// 执行指令条件更新、回执、终止和终态保护测试。
package flowstore

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// updateFixture 将事务测试的公共上下文收敛为一个参数对象。
type updateFixture struct {
	t  *testing.T // 当前测试。
	f  *fixture   // 隔离数据库。
	tx *ent.Tx    // 当前事务。
}

// execute 使用既有 flow 状态转换生成下一对象。
func execute(t *testing.T, current flow.Execution, command flow.Command) flow.Execution {
	t.Helper()
	next, err := flow.Execute(current, command)
	if err != nil {
		t.Fatal(err)
	}
	return next
}

// command 构造已在外层完成核权的执行命令。
func command(current flow.Execution, action string, at time.Time) flow.Command {
	return flow.Command{Action: action, ExpectedVersion: current.Version, At: at, Authorized: true,
		InitiatorKey: current.InitiatorKey, Eligible: true}
}

// update 保存下一对象并要求返回最新持久化行。
func (x updateFixture) update(before *ent.HcmExecution, next flow.Execution, at time.Time) *ent.HcmExecution {
	x.t.Helper()
	row, err := Update(x.f.ctx, x.tx, UpdateExecution{Before: before, Next: next, At: at})
	if err != nil {
		x.t.Fatal(err)
	}
	return row
}

// createAndDispatch 在同一事务中创建并登记第一次真实尝试。
func (x updateFixture) createAndDispatch(in NewExecution) *ent.HcmExecution {
	x.t.Helper()
	row, err := Create(x.f.ctx, x.tx, in)
	if err != nil {
		x.t.Fatal(err)
	}
	next := execute(x.t, in.Value, command(in.Value, "DISPATCH", in.Value.DueAt))
	row = x.update(row, next, in.Value.DueAt)
	if row.State != "CHECKING" || row.Version != 2 || row.AttemptNo != 1 || row.LastCheckedAt != nil {
		x.t.Fatalf("首次尝试保存错误：%#v", row)
	}
	return row
}

// applyCurrentReceipt 回读当前值并用既有 flow 核对成功回执。
func (x updateFixture) applyCurrentReceipt(before *ent.HcmExecution, at time.Time) (flow.Execution, *ent.HcmExecution) {
	x.t.Helper()
	current, err := Read(before, "person")
	if err != nil {
		x.t.Fatal(err)
	}
	receipt := flow.Receipt{Identity: current.Identity, AttemptNo: current.AttemptNo, Outcome: "APPLIED", ReceiptKey: "receipt", ResultRef: "fact"}
	next, err := flow.ApplyReceipt(current, receipt)
	if err != nil {
		x.t.Fatal(err)
	}
	row := x.update(before, next, at)
	checkAppliedRow(x.t, row, at)
	return next, row
}

// checkAppliedRow 核对回执、事实、完成时刻及最近核对时刻。
func checkAppliedRow(t *testing.T, row *ent.HcmExecution, at time.Time) {
	t.Helper()
	if row.State != "APPLIED" || row.Version != 3 || row.ReceiptKey == nil || *row.ReceiptKey != "receipt" ||
		row.ResultRef == nil || *row.ResultRef != "fact" || row.FinishedAt == nil || !row.FinishedAt.Equal(at) ||
		row.LastCheckedAt == nil || !row.LastCheckedAt.Equal(at) {
		t.Fatalf("成功回执保存错误：%#v", row)
	}
}

// TestUpdateSameTransaction 同一事务可连续登记尝试并确认回执。
func TestUpdateSameTransaction(t *testing.T) {
	f, in := setup(t), newInput()
	var want flow.Execution
	withTx(t, f, func(tx *ent.Tx) {
		x := updateFixture{t: t, f: f, tx: tx}
		row := x.createAndDispatch(in)
		want, _ = x.applyCurrentReceipt(row, testNow().Add(time.Hour))
	})
	row, err := f.db.HcmExecution.Get(f.ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Read(row, "person")
	if err != nil {
		t.Fatal(err)
	}
	requireExecution(t, got, want)
}

// TestUpdateTermination 终止意图和完成时刻均随同一版本落库。
func TestUpdateTermination(t *testing.T) {
	f, in := setup(t), newInput()
	withTx(t, f, func(tx *ent.Tx) {
		x := updateFixture{t: t, f: f, tx: tx}
		row, err := Create(f.ctx, tx, in)
		if err != nil {
			t.Fatal(err)
		}
		blocked := command(in.Value, "DISPATCH", in.Value.DueAt)
		blocked.Eligible = false
		next := execute(t, in.Value, blocked)
		row = x.update(row, next, testNow())
		row = x.terminateCurrent(row)
		checkTerminatedRow(t, row, testNow().Add(2*time.Hour))
		forbidden := next
		forbidden.Version, forbidden.State = row.Version+1, "READY"
		_, err = Update(f.ctx, tx, UpdateExecution{Before: row, Next: forbidden, At: testNow().Add(3 * time.Hour)})
		requireError(t, err, flow.ErrConflict)
	})
}

// terminateCurrent 对未发送的受阻指令登记永久终止。
func (x updateFixture) terminateCurrent(before *ent.HcmExecution) *ent.HcmExecution {
	x.t.Helper()
	current, err := Read(before, "person")
	if err != nil {
		x.t.Fatal(err)
	}
	at := testNow().Add(2 * time.Hour)
	stop := command(current, "TERMINATE", at)
	stop.Permanent, stop.CommandID, stop.Reason, stop.EvidenceRef = true, 45, "永久失权", "proof"
	next := execute(x.t, current, stop)
	return x.update(before, next, at)
}

// checkTerminatedRow 核对终止命令、证据及两个业务时刻。
func checkTerminatedRow(t *testing.T, row *ent.HcmExecution, at time.Time) {
	t.Helper()
	if row.State != "TERMINATED" || row.TerminateCommandID == nil || *row.TerminateCommandID != 45 ||
		row.EvidenceRef == nil || *row.EvidenceRef != "proof" || row.TerminateRequestedAt == nil ||
		!row.TerminateRequestedAt.Equal(at) || row.FinishedAt == nil || !row.FinishedAt.Equal(at) {
		t.Fatalf("终止结果保存错误：%#v", row)
	}
}

// TestUpdateConflict 条件更新拒绝旧版本、跳版、异指令及异修订。
func TestUpdateConflict(t *testing.T) {
	f, in := setup(t), newInput()
	withTx(t, f, func(tx *ent.Tx) {
		x := updateFixture{t: t, f: f, tx: tx}
		created, err := Create(f.ctx, tx, in)
		if err != nil {
			t.Fatal(err)
		}
		next := execute(t, in.Value, command(in.Value, "DISPATCH", in.Value.DueAt))
		current := x.update(created, next, testNow())
		x.checkConflicts(created, current, next)
	})
}

// checkConflicts 分别验证旧版本、跳版、异指令和异修订条件。
func (x updateFixture) checkConflicts(created, current *ent.HcmExecution, next flow.Execution) {
	x.t.Helper()
	x.rejectConflict(created, next)
	skipped := next
	skipped.Version = current.Version + 2
	x.rejectConflict(current, skipped)
	other := next
	other.Version, other.Identity.InstructionKey = current.Version+1, "other"
	x.rejectConflict(current, other)
	wrongRevision := *current
	wrongRevision.RevisionID++
	revisionNext := next
	revisionNext.Version = current.Version + 1
	x.rejectConflict(&wrongRevision, revisionNext)
}

// rejectConflict 要求冲突时不返回部分更新行。
func (x updateFixture) rejectConflict(before *ent.HcmExecution, next flow.Execution) {
	x.t.Helper()
	row, err := Update(x.f.ctx, x.tx, UpdateExecution{Before: before, Next: next, At: testNow().Add(time.Hour)})
	if row != nil {
		x.t.Fatalf("冲突返回了更新行：%#v", row)
	}
	requireError(x.t, err, flow.ErrConflict)
}

// TestUpdateInput 空事务、空前行和缺失数据库时刻必须拒绝。
func TestUpdateInput(t *testing.T) {
	f, in := setup(t), newInput()
	withTx(t, f, func(tx *ent.Tx) {
		row, err := Create(f.ctx, tx, in)
		if err != nil {
			t.Fatal(err)
		}
		next := execute(t, in.Value, command(in.Value, "DISPATCH", in.Value.DueAt))
		_, err = Update(f.ctx, nil, UpdateExecution{Before: row, Next: next, At: testNow()})
		requireError(t, err, flow.ErrInvalid)
		_, err = Update(f.ctx, tx, UpdateExecution{Next: next, At: testNow()})
		requireError(t, err, flow.ErrInvalid)
		_, err = Update(f.ctx, tx, UpdateExecution{Before: row, Next: next})
		requireError(t, err, flow.ErrInvalid)
	})
}

// TestUpdateClearsRestoredOutcome 恢复和再次投递必须同步清除旧可空字段。
func TestUpdateClearsRestoredOutcome(t *testing.T) {
	f, in := setup(t), newInput()
	withTx(t, f, func(tx *ent.Tx) {
		x := updateFixture{t: t, f: f, tx: tx}
		row := x.createAndDispatch(in)
		row = x.blockCurrent(row)
		x.restoreAndDispatch(row)
	})
}

// blockCurrent 用封止回执保存一次未生效尝试及证据。
func (x updateFixture) blockCurrent(before *ent.HcmExecution) *ent.HcmExecution {
	x.t.Helper()
	current, err := Read(before, "person")
	if err != nil {
		x.t.Fatal(err)
	}
	receipt := flow.Receipt{Identity: current.Identity, AttemptNo: current.AttemptNo, Outcome: "NOT_APPLIED", Sealed: true, EvidenceRef: "proof"}
	next, err := flow.ApplyReceipt(current, receipt)
	if err != nil {
		x.t.Fatal(err)
	}
	row := x.update(before, next, testNow().Add(time.Hour))
	if row.EvidenceRef == nil || *row.EvidenceRef != "proof" || row.IssueCode == nil {
		x.t.Fatalf("未生效证据保存错误：%#v", row)
	}
	return row
}

// restoreAndDispatch 核对恢复清原因、再次投递清证据。
func (x updateFixture) restoreAndDispatch(before *ent.HcmExecution) {
	x.t.Helper()
	current, err := Read(before, "person")
	if err != nil {
		x.t.Fatal(err)
	}
	next := execute(x.t, current, command(current, "RESTORE", testNow().Add(2*time.Hour)))
	row := x.update(before, next, testNow().Add(2*time.Hour))
	if row.IssueCode != nil || row.EvidenceRef == nil {
		x.t.Fatalf("恢复时旧字段清除错误：%#v", row)
	}
	current = next
	next = execute(x.t, current, command(current, "DISPATCH", testNow().Add(3*time.Hour)))
	row = x.update(row, next, testNow().Add(3*time.Hour))
	if row.EvidenceRef != nil || row.IssueCode != nil {
		x.t.Fatalf("再次投递保留了旧证据：%#v", row)
	}
}

// TestUpdateProtectsStoredTerminal 数据库已完成的同版记录也不接受旧快照覆盖。
func TestUpdateProtectsStoredTerminal(t *testing.T) {
	f, in := setup(t), newInput()
	withTx(t, f, func(tx *ent.Tx) {
		created, err := Create(f.ctx, tx, in)
		if err != nil {
			t.Fatal(err)
		}
		next := execute(t, in.Value, command(in.Value, "DISPATCH", in.Value.DueAt))
		// 模拟快照读取后另一写入已完成结果但旧快照仍未变化。
		err = tx.HcmExecution.UpdateOneID(created.ID).SetState("APPLIED").SetFinishedAt(testNow()).Exec(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		row, err := Update(f.ctx, tx, UpdateExecution{Before: created, Next: next, At: testNow()})
		if row != nil {
			t.Fatalf("旧快照覆盖了数据库终态：%#v", row)
		}
		requireError(t, err, flow.ErrConflict)
	})
}
