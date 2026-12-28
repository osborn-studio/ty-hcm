// 同一办理事务先保存反向依据，再变更映射与身份资格。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// persist 任何一项失败都会回滚审批效果、清退、交接和审计。
func (c *identityChange) persist(log *changeBatch) error {
	if err := c.history(log); err != nil {
		return err
	}
	if err := c.applyIdentity(log); err != nil {
		return err
	}
	// 合并或拆回改变候选归属时，同事务作废并重派在办同名组。
	if c.number == nil {
		if err := c.refreshOtherNames(c.subject, log.cmd); err != nil {
			return err
		}
	}
	return c.Tx.HcmPerChange.CreateBulk(log.changes...).Exec(c.ctx)
}

// applyIdentity 工号更正不触发账号解绑。
func (c *identityChange) applyIdentity(log *changeBatch) error {
	if c.number != nil {
		return c.correctNumber(log)
	}
	if err := c.unbind(); err != nil {
		return err
	}
	if err := c.canonical(log); err != nil {
		return err
	}
	// 只有双档正式申请才有逐公司核准的主号清单。
	if c.pair != nil {
		if err := c.pair.companyNumbers(log); err != nil {
			return err
		}
		if err := c.pair.persistCard(log); err != nil {
			return err
		}
	}
	return c.handoffs(log)
}

// history 必须插入整份更正依据，原批准修订不得更新。
func (c *identityChange) history(log *changeBatch) error {
	rows := c.rows(c.row.ID)
	if err := perstore.CheckResolutionHistory(rows, c.prior); err != nil {
		return err
	}
	create := make([]*ent.HcmPerResolutionCreate, 0, len(rows))
	for _, r := range rows {
		create = append(create, c.Tx.HcmPerResolution.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(r.RevisionID).
			SetOrdinal(r.Ordinal).SetKind(r.Kind).SetTargetType(r.TargetType).SetTargetKey(r.TargetKey).SetOldPersonID(*r.OldPersonID).
			SetNewPersonID(*r.NewPersonID).SetBeforeRef(r.BeforeRef).SetAfterRef(r.AfterRef).SetProofRef(r.ProofRef))
	}
	// 按实际入库编号记录操作依据。
	saved, err := c.Tx.HcmPerResolution.CreateBulk(create...).Save(c.ctx)
	if err != nil {
		return err
	}
	for _, r := range saved {
		log.add("RESOLUTION", r.ID, 1).SetBeforeRef(r.BeforeRef).SetAfterRef(r.AfterRef)
	}
	return nil
}

// correctNumber 不改原凭据和期间，另立已批准的现号。
func (c *identityChange) correctNumber(log *changeBatch) error {
	r := c.number
	err := c.Tx.HcmPerIdentifier.UpdateOne(r).Where(hcmperidentifier.Version(r.Version), hcmperidentifier.ReplacedByIsNil()).
		SetReplacedBy(c.row.ID).SetUpdatedAt(c.Now).AddVersion(1).Exec(c.ctx)
	if err != nil {
		return err
	}
	// 保留原有效期间并使用新修订号。
	next, err := c.Tx.HcmPerIdentifier.Create().SetTenantID(r.TenantID).SetOriginBookID(c.q.Book).SetRevisionID(c.row.ID).
		SetPersonID(r.PersonID).SetKind(r.Kind).SetNamespace(r.Namespace).SetSourceKey(r.SourceKey).SetValueKey(c.r.NewStaff).
		SetProofRef(c.r.Proof).SetValidFrom(r.ValidFrom).SetNillableValidUntil(r.ValidUntil).Save(c.ctx)
	if err != nil {
		return err
	}
	log.add("IDENTIFIER", r.ID, r.Version+1).SetBeforeRef("staff:" + r.ValueKey)
	log.add("IDENTIFIER", next.ID, 1)
	return nil
}

// canonical 合并保留永久记录，拆分只解除已核定的对应指向。
func (c *identityChange) canonical(log *changeBatch) error {
	r := c.subject
	q := c.Tx.HcmPerPerson.UpdateOne(r).Where(hcmperperson.Version(r.Version)).SetUpdatedAt(c.Now).AddVersion(1)
	if c.proof.Value == "MERGE" {
		q.SetState("MERGED").SetCanonicalID(c.to.ID)
	} else {
		q.SetState("ACTIVE").ClearCanonicalID()
	}
	// 原批准和人员键保持不变。
	if err := q.Exec(c.ctx); err != nil {
		return err
	}
	log.add("PERSON", r.ID, r.Version+1).SetBeforeRef("person:" + c.r.From)
	return nil
}

// handoffs 封存工资和考勤只能产生新的待核交接。
func (c *identityChange) handoffs(log *changeBatch) error {
	if len(c.r.Sealed) == 0 {
		return nil
	}
	var create []*ent.HcmPerHandoffCreate
	for i, key := range c.r.Sealed {
		create = append(create, c.Tx.HcmPerHandoff.Create().SetTenantID(c.q.Tenant).SetBookID(c.q.Book).SetRevisionID(c.row.ID).
			SetEmploymentID(c.job.ID).SetKind("CORRECTION").SetSourceItem(key).SetPeriodKey(c.q.Day.Format("2006-01")).
			SetOwnerKey(c.proof.Owner).SetInstructionKey(fmt.Sprintf("PER-CORR-%d-%d", c.row.ID, i+1)).SetState("PENDING").SetPayloadRef(c.revisionRef()))
	}
	// 不登记任何外部完成回执。
	rows, err := c.Tx.HcmPerHandoff.CreateBulk(create...).Save(c.ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		log.add("HANDOFF", r.ID, 1)
	}
	return nil
}
