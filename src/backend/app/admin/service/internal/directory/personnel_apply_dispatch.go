// 每个组在独立短事务受理，进程中断可按原命令继续。
package directory

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// dispatch 业务错误独立记录，连接错误保留原选择等待核验。
func (a *applyRun) dispatch(ctx context.Context, s SelfAccess) error {
	failed := 0
	for _, g := range a.todo {
		err := s.fileWork(ctx, a.id, true, func(x *importSession) error { return a.submit(x, g) })
		if errors.Is(err, roles.ErrConflict) || errors.Is(err, roles.ErrInvalid) || errors.Is(err, roles.ErrNotFound) {
			failed++
			err = s.fileWork(ctx, a.id, true, func(x *importSession) error { return a.fail(x, g) })
		}
		if err != nil {
			return err
		}
	}
	// 若最后一组已提交但批次终态尚未写入，重试只需汇总。
	if err := s.fileWork(ctx, a.id, true, a.settle); err != nil {
		return err
	}
	if failed > 0 && failed == len(a.todo) {
		return roles.ErrConflict
	}
	return nil
}

// current 只能接手原批次原版本的未完成组。
func (a *applyRun) current(x *importSession, g *ent.HcmPerGroup) (bool, error) {
	b, err := x.applyBatch(a.in.Batch)
	if err != nil {
		return false, err
	}
	if b.State != "PROCESSING" || b.Version != a.b.Version {
		return false, nil
	}
	// 只有同一版本的已选组才可以继续。
	selected, err := x.Tx.HcmPerGroup.Query().Where(hcmpergroup.ID(g.ID), hcmpergroup.BatchID(b.ID), hcmpergroup.State("SELECTED")).Exist(x.ctx)
	if err != nil || !selected {
		return false, err
	}
	return true, a.check(x, b)
}

// submit 组内任一行失败，连同草稿和组回执一并回滚。
func (a *applyRun) submit(x *importSession, g *ent.HcmPerGroup) error {
	if ok, err := a.current(x, g); err != nil || !ok {
		return err
	}
	data := a.byKey[g.GroupKey]
	proof, err := x.proofs([]perfile.Group{data})
	if err != nil {
		return err
	}
	if !a.validProof(proof, g) {
		return roles.ErrConflict
	}
	// 企业写锁内检查其他批次已受理的来源和原单归属。
	ref, err := a.application(x, g, data)
	if err != nil {
		return err
	}
	return x.Tx.HcmPerGroup.UpdateOneID(g.ID).Where(hcmpergroup.State("SELECTED")).
		SetCaseID(ref.record).SetRevisionID(ref.revision).SetState(ref.state).AddVersion(1).SetUpdatedAt(x.Now).Exec(x.ctx)
}

// finishImports 原单生效、执行结果和批次回执同一事务落库。
func (t *entryExecution) finishImports() error {
	r := t.row
	return t.Tx.HcmPerGroup.Update().Where(hcmpergroup.TenantID(r.TenantID), hcmpergroup.BookID(r.BookID),
		hcmpergroup.CaseID(r.CaseID), hcmpergroup.State("ACCEPTED")).SetState("APPLIED").SetUpdatedAt(t.Now).AddVersion(1).Exec(t.ctx)
}

// fail 不覆盖并发执行成功的回执。
func (a *applyRun) fail(x *importSession, g *ent.HcmPerGroup) error {
	b, err := x.applyBatch(a.in.Batch)
	if err != nil || b.State != "PROCESSING" || b.Version != a.b.Version {
		return err
	}
	return x.Tx.HcmPerGroup.Update().Where(hcmpergroup.ID(g.ID), hcmpergroup.BatchID(b.ID), hcmpergroup.State("SELECTED")).
		SetState("FAILED").SetIssueCode("SOURCE_CONFLICT").AddVersion(1).SetUpdatedAt(x.Now).Exec(x.ctx)
}

// settle 未选的合格组保留待办，不能整体宣称已生效。
func (a *applyRun) settle(x *importSession) error {
	b, err := x.applyBatch(a.in.Batch)
	if err != nil || b.State != "PROCESSING" || b.Version != a.b.Version {
		return err
	}
	gs, err := x.groups(b)
	if err != nil {
		return err
	}
	return x.completeSelection(b, gs)
}

// completeSelection 最后一组完成后一起结算选择状态。
func (x *importSession) completeSelection(b *ent.HcmPerBatch, gs groupList) error {
	waiting := false
	for _, g := range gs {
		if g.State == "SELECTED" {
			return roles.ErrConflict
		}
		waiting = waiting || g.State == "ELIGIBLE"
	}
	// 本轮全部提交后解除同范围处理限制。
	u := x.Tx.HcmPerBatch.UpdateOneID(b.ID).Where(hcmperbatch.Version(b.Version)).ClearLeaseUntil().AddVersion(1).SetUpdatedAt(x.Now)
	if waiting {
		return u.SetState("WAITING").Exec(x.ctx)
	}
	return u.SetState("COMPLETED").SetFinishedAt(x.Now).Exec(x.ctx)
}
