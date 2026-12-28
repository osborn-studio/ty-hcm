// 异动只接续指定雇佣属性，实占、任职和其他雇佣保持不变。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
)

// persistTerms 交接、旧段结束、新段和审计必须随同一个执行回执提交。
func (v *termChange) persistTerms(cmd, event int64) error {
	log := v.changeLog(cmd, event)
	// 提前结束、身份更正、离职及额外任职各走专用持久化。
	if done, err := v.persistSpecial(log); done || err != nil {
		return err
	}
	return v.saveAttribute(log)
}

// persistSpecial 先分派会改写任职段或依据的专用结局。
func (v *termChange) persistSpecial(log *changeBatch) (bool, error) {
	switch {
	case v.end != nil:
		return true, v.persistEnd(log)
	case v.correction != nil:
		return true, v.correction.persist(log)
	case v.leaving != nil:
		return true, v.leaving.persistExit(log)
	case additionalAssignment(v.proof.Axis):
		return true, v.transfer.persistAdditional(log)
	case v.transfer != nil:
		return true, v.persistTransfer(log)
	default:
		return false, nil
	}
}

// persistTransfer 转移原授权并写入调动双侧任职。
func (v *termChange) persistTransfer(log *changeBatch) error {
	if v.access != nil {
		if err := v.access.clearAccess(log); err != nil {
			return err
		}
	}
	return v.transfer.persist(log)
}

// saveAttribute 处理不改变任职的普通属性。
func (v *termChange) saveAttribute(log *changeBatch) error {
	if v.relationMove() {
		return v.relation.apply(log)
	}
	if v.salary != nil {
		if err := v.replaceSalary(log); err != nil {
			return err
		}
	}
	if v.proof.Value != "" {
		if err := v.replaceTerm(log); err != nil {
			return err
		}
	}
	// 是否交接独立于是否写入正式待遇。
	if v.proof.Axis == "PAY_BASIS" {
		if err := v.payHandoff(log); err != nil {
			return err
		}
	}
	return v.Tx.HcmPerChange.CreateBulk(log.changes...).Exec(v.ctx)
}

// replaceTerm 同轴旧段以新段首日为排他终点。
func (v *termChange) replaceTerm(log *changeBatch) error {
	p, q := v.proof, v.q
	if old := v.previous; old != nil {
		err := v.Tx.HcmPerTerm.UpdateOne(old).Where(hcmperterm.ValidUntilIsNil(), hcmperterm.ReplacedByIsNil()).SetValidUntil(q.Day).Exec(v.ctx)
		if err != nil {
			return err
		}
		log.add(p.Axis, old.ID, 2).SetBeforeRef(fmt.Sprintf("%s:%d:1", p.Axis, old.ID))
	}
	return v.newTerm(log)
}

// newTerm 正式待遇只能引用独立核准的版本。
func (v *termChange) newTerm(log *changeBatch) error {
	p, q := v.proof, v.q
	ref := v.revisionRef()
	if v.source != nil {
		ref = v.source.ApprovalRef
	}
	if p.Axis == "PAY_BASIS" && v.salary == nil {
		ref = p.Proof
	}
	// 新行只带受控引用。
	row, err := v.Tx.HcmPerTerm.Create().SetTenantID(q.Tenant).SetOriginBookID(q.Book).SetRevisionID(v.row.ID).
		SetEmploymentID(v.job.ID).SetAxis(p.Axis).SetValueKey(p.Value).SetValidFrom(q.Day).SetProofRef(ref).Save(v.ctx)
	if err != nil {
		return err
	}
	log.add(p.Axis, row.ID, 1)
	return nil
}

// payHandoff 仅创建待接收记录，不能代替下游确认或计算工资。
func (v *termChange) payHandoff(log *changeBatch) error {
	p, q := v.proof, v.q
	row, err := v.Tx.HcmPerHandoff.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetRevisionID(v.row.ID).
		SetEmploymentID(v.job.ID).SetKind("PAY_BASIS").SetSourceItem(q.Key).SetPeriodKey(q.Day.Format("2006-01")).
		SetOwnerKey(p.Owner).SetInstructionKey(v.handoffKey()).SetState("PENDING").SetPayloadRef(v.revisionRef()).Save(v.ctx)
	if err != nil {
		return err
	}
	log.add("HANDOFF", row.ID, 1)
	return nil
}
