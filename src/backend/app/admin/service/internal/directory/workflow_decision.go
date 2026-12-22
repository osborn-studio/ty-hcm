package directory

import (
	"crypto/rand"
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmfileref"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
)

// decide 复用既有状态机，提交预览和确认始终使用实时路由。
func (t *ticket) decide(q *api.WorkAction) error {
	if t.row == nil {
		return t.createCase()
	}
	p, basis := t.preview(q)
	if q.Action == "SUBMIT" && len(p.Missing) > 0 {
		return ErrInvalid
	}
	if q.Action != "SAVE" && q.Proof != p.Proof {
		return ErrConflict
	}
	c := flow.Decision{Action: q.Action, Actor: workActor(t.me), Authorized: true, Number: q.Revision, ExpectedVersion: q.Version, Generation: q.Generation,
		Complete: len(p.Missing) == 0, Current: basis, Preview: basis, Route: t.route(t.Value.Step), Next: t.route(t.Value.Step + 1), Reason: q.Reason}
	if q.Action == "REASSIGN" {
		c.Next = c.Route
	}
	c.Exceptional = t.exceptional()
	c.Terminated = t.execution != nil && t.execution.State == "TERMINATED"
	return t.transition(c, q)
}

// createCase 首次保存和初版修订一并写入。
func (t *ticket) createCase() error {
	a := t.Actor
	row, err := t.Tx.HcmCase.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).SetBusinessCode(t.Form.Business).
		SetObjectKey(rand.Text()).SetCompanyKey(t.Form.ObjectId).Save(t.ctx)
	if err != nil {
		return err
	}
	t.record = row
	return t.insertRow()
}

// newRevision 退回和撤回均保留前次受理原文。
func (t *ticket) newRevision() error {
	t.Approved = flow.Actor{}
	t.ReturnedByException = false
	t.tasks, t.execution = nil, nil
	return t.insertRow()
}

// insertRow 新修订建立对上一修订的唯一引用。
func (t *ticket) insertRow() error {
	a, v := t.Actor, t.Value
	data, err := json.Marshal(t.workData)
	if err != nil {
		return err
	}
	b := t.Tx.HcmRevision.Create().SetTenantID(int64(a.TenantID)).SetBookID(a.BookID).SetCaseID(t.record.ID).
		SetRevisionNo(v.Number).SetOwnerMemberID(int64(v.Owner.MemberID)).SetOwnerBindingID(v.Owner.BindingID).
		SetFormKey("org").SetFormVersion("1").SetSubjectKey(t.Form.ObjectId).SetPayload(data).SetApprovalState(v.State)
	if t.row != nil {
		b.SetPreviousID(t.row.ID)
		if err = t.bumpCase(); err != nil {
			return err
		}
	}
	t.row, err = b.Save(t.ctx)
	if err != nil {
		return err
	}
	return t.saveFile()
}

// bumpCase 比较原单版本，防止过期更新覆盖新修订。
func (t *ticket) bumpCase() error {
	r := t.record
	next, err := t.Tx.HcmCase.UpdateOne(r).Where(hcmcase.Version(r.Version), hcmcase.CurrentNo(r.CurrentNo)).
		SetCurrentNo(t.Value.Number).AddVersion(1).SetUpdatedAt(t.Now).Save(t.ctx)
	if ent.IsNotFound(err) {
		return ErrConflict
	}
	t.record = next
	return err
}

// updateRow 状态与冻结依据在同一行按原版本推进。
func (t *ticket) updateRow(q *api.WorkAction) error {
	if err := t.bumpCase(); err != nil {
		return err
	}
	v := t.Value
	data, err := json.Marshal(t.workData)
	if err != nil {
		return err
	}
	b := t.Tx.HcmRevision.UpdateOne(t.row).Where(hcmrevision.Version(q.Version)).SetVersion(v.Version).SetUpdatedAt(t.Now).
		SetPayload(data).SetApprovalState(v.State)
	t.setDecision(b, data, q)
	t.row, err = b.Save(t.ctx)
	if err == nil && q.Action == "SAVE" {
		return t.saveFile()
	}
	return err
}

// saveFile 草稿变更取消旧材料引用，绝不覆盖已受理版本。
func (t *ticket) saveFile() error {
	_, err := t.Tx.HcmFileRef.Update().Where(hcmfileref.RevisionID(t.row.ID), hcmfileref.RemovedAtIsNil()).SetRemovedAt(t.Now).Save(t.ctx)
	if err != nil || t.Form.EvidenceId == "" {
		return err
	}
	v, ok := t.material()
	if !ok {
		return ErrConflict
	}
	return t.linkFile(v)
}

// transition 按状态机返回值同步更新任务及修订。
func (t *ticket) transition(c flow.Decision, q *api.WorkAction) error {
	before := t.Value
	next, err := flow.Decide(before, c)
	if err != nil {
		return err
	}
	t.Value = next
	t.ReturnedByException = q.Action == "EXCEPTION_RETURN"
	if next.Number != before.Number {
		return t.newRevision()
	}
	if next.State == "APPROVED" {
		t.Approved = c.Actor
	}
	if err = t.updateRow(q); err != nil {
		return err
	}
	return t.advanceTask(before, q)
}

// setDecision 互斥写入状态和异常字段。
func (t *ticket) setDecision(b *ent.HcmRevisionUpdateOne, data []byte, q *api.WorkAction) {
	v := t.Value
	t.setStep(b)
	if q.Action == "SUBMIT" && v.State == "PENDING" {
		b.SetSnapshot(data).SetSubmittedAt(t.Now).SetAcceptNo("HR-" + rand.Text()).SetFlowRuleID(v.Frozen.RuleID).
			SetEffectiveAt(v.Frozen.EffectiveAt).SetBusinessDate(orgDate(t.Form.Organization.EffectiveOn)).SetSubmitterBindingID(v.Submitter.BindingID)
	}
	if v.Reason != "" {
		b.SetDecisionReason(v.Reason)
	}
	if v.Step == 0 && v.State != "DRAFT" {
		b.SetDecidedAt(t.Now)
	}
}

// setStep 受阻和恢复更新同一列时只做一次赋值。
func (t *ticket) setStep(b *ent.HcmRevisionUpdateOne) {
	v := t.Value
	if v.Step > 0 {
		b.SetCurrentStep(v.Step)
	} else {
		b.ClearCurrentStep()
	}
	if v.IssueCode != "" {
		b.SetIssueCode(v.IssueCode).SetIssueAt(t.Now)
	} else {
		b.ClearIssueAt().ClearIssueCode()
	}
}

// linkFile 未变更的同一材料版本只恢复原关联。
func (t *ticket) linkFile(v workFile) error {
	raw, err := json.Marshal([]string{v.Object})
	if err != nil {
		return err
	}
	old, err := t.Tx.HcmFileRef.Query().Where(hcmfileref.RevisionID(t.row.ID), hcmfileref.FileID(int64(v.ID)), hcmfileref.FileVersion(v.Version)).Only(t.ctx)
	if err == nil {
		if old.ContentDigest != t.Evidence {
			return ErrConflict
		}
		return t.Tx.HcmFileRef.UpdateOne(old).ClearRemovedAt().AddVersion(1).Exec(t.ctx)
	}
	if !ent.IsNotFound(err) {
		return err
	}
	return t.Tx.HcmFileRef.Create().SetTenantID(int64(t.Actor.TenantID)).SetBookID(t.Actor.BookID).SetSlotKey("org").
		SetRevisionID(t.row.ID).SetFileID(int64(v.ID)).SetFileVersion(v.Version).SetContentDigest(t.Evidence).SetCoverage(raw).Exec(t.ctx)
}
