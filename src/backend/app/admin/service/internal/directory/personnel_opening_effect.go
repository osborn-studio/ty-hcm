// 核准后的整组采用使用通用执行指令和不可重复的落库回执。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/flowstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// openingExecution 与业务建档同一事务记录本地指令，无外部发单。
func (x *openingSession) openingExecution() (flow.Execution, *ent.HcmExecution, error) {
	id := flow.Effect{TenantID: x.Actor.TenantID, BookID: x.lookup.Book, InstructionKey: fmt.Sprintf("opening-%d", x.rev.ID), HandlerCode: "PER_OPENING", EffectKey: x.openingCaseKey(), InputDigest: x.frozen.Facts}
	ready := flow.Execution{Identity: id, InitiatorKey: x.frozen.Actor, State: "READY", Version: 1, DueAt: x.Now}
	newRow := flowstore.NewExecution{RevisionID: x.rev.ID, InitiatorBindingID: x.frozen.Binding, OwnerMemberID: int64(x.frozen.Member), ExecutorKey: x.access.q.Actor, Value: ready}
	row, err := flowstore.Create(x.ctx, x.Tx, newRow)
	if err != nil {
		return ready, nil, err
	}
	// 独立核对已重取双方授权，未实际派发前不登记完成。
	next, err := flow.Execute(ready, flow.Command{Action: "DISPATCH", ExpectedVersion: 1, At: x.Now, Authorized: true, Eligible: true, InitiatorKey: x.frozen.Actor})
	if err != nil {
		return ready, nil, err
	}
	current, err := flowstore.Update(x.ctx, x.Tx, flowstore.UpdateExecution{Before: row, Next: next, At: x.Now})
	return next, current, err
}

// openingEffect 席位与待遇均已建成后，先验同一指令的回执，再登记不可重复来源。
func (x *openingSession) openingEffect() error {
	pending, row, err := x.openingExecution()
	if err != nil {
		return err
	}
	receipt := flow.Receipt{Identity: pending.Identity, AttemptNo: pending.AttemptNo, Outcome: "APPLIED", ReceiptKey: x.in.RequestId, ResultRef: fmt.Sprintf("group:%d", x.group.ID)}
	next, err := flow.ApplyReceipt(pending, receipt)
	if err != nil {
		return err
	}
	if _, err = flowstore.Update(x.ctx, x.Tx, flowstore.UpdateExecution{Before: row, Next: next, At: x.Now}); err != nil {
		return err
	}
	// 来源防重与采用同生共灭。
	return x.saveOpeningEffect(row.ID, next.ResultRef)
}

// saveOpeningEffect 原来登记的来源和生效记录逐项对应，已采用旧行不重复登记。
func (x *openingSession) saveOpeningEffect(exec int64, result string) error {
	claims, err := x.revisionClaims()
	if err != nil {
		return err
	}
	for _, y := range x.parts {
		if !claims[y.origin] {
			continue
		}
		if err := y.recordPartEffect(exec, result); err != nil {
			return err
		}
	}
	return x.finishOpening()
}

// recordPartEffect 逐项核销原工号占用并登记同一执行回执。
func (x *openingSession) recordPartEffect(exec int64, result string) error {
	source := x.openingClaim()
	if err := source.close("APPLIED"); err != nil {
		return err
	}
	err := x.Tx.HcmPerEffect.Create().SetTenantID(x.lookup.Tenant).SetBookID(x.lookup.Book).SetRevisionID(x.rev.ID).
		SetSourceSystem(source.system).SetSourceKind(source.kind).SetSourceKey(source.key).SetSourceVersion(source.version).
		SetDigest(source.digest).SetExecutionID(exec).SetResultRef(result).SetAppliedAt(x.Now).Exec(x.ctx)
	return err
}

// finishOpening 单组只更新已独立批准且仍与原尝试对应的明细。
func (x *openingSession) finishOpening() error {
	n, err := x.Tx.HcmPerImportLine.Update().Where(l.TenantID(x.lookup.Tenant), l.GroupID(x.group.ID), l.AttemptKey(x.frozen.Attempt), l.State("APPROVED")).
		SetState("APPLIED").AddVersion(1).SetUpdatedAt(x.Now).Save(x.ctx)
	if err != nil {
		return err
	}
	if n != len(x.unit.Lines) {
		return roles.ErrConflict
	}
	group, err := x.Tx.HcmPerGroup.UpdateOne(x.group).SetState("APPLIED").AddVersion(1).SetUpdatedAt(x.Now).Save(x.ctx)
	if err != nil {
		return err
	}
	return x.closeOpeningBatch(group)
}

// closeOpeningBatch 只结清原受理范围的待核批，不让通用预检任务重新接手。
func (x *openingSession) closeOpeningBatch(group *ent.HcmPerGroup) error {
	batch, err := x.Tx.HcmPerBatch.UpdateOneID(group.BatchID).Where(b.TenantID(x.lookup.Tenant), b.BookID(x.lookup.Book), b.BindingID(x.frozen.Binding), b.Kind("IMPORT"), b.State("WAITING"), b.ExpiresAtGT(x.Now)).
		SetState("PROCESSING").SetLeaseUntil(x.Now.Add(2 * time.Minute)).SetUpdatedAt(x.Now).AddVersion(1).Save(x.ctx)
	if err != nil {
		return err
	}
	return x.completeSelection(batch, groupList{group})
}
