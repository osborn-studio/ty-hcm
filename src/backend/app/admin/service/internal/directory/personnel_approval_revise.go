// 重送建立新修订。保留原修订、原引用与永久不变的预留段号。
package directory

import (
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// reviseEntry 保留原稿和材料，丢弃已结束的审批进度和旧预览。
func (t *approvalTicket) reviseEntry() error {
	if err := t.bumpCase(); err != nil {
		return err
	}
	original := t.row
	p := t.body.entryPayload
	same := t.Value.Owner.BindingID == original.OwnerBindingID && p.Owner == t.Value.Owner.PersonKey && int64(t.Value.Owner.MemberID) == original.OwnerMemberID
	// 登记原单按当前办理身份开新稿，接手不能清空原表单。
	if t.owners != nil {
		if t.Value.Owner.BindingID != t.owners.docket.OwnerBindingID {
			return ErrConflict
		}
		p.Owner, same = t.Value.Owner.PersonKey, true
	}
	if !same {
		// 接手人须重新提供业务字段和私有材料，原件始终保留在旧修订。
		p.Owner, p.Data = t.Value.Owner.PersonKey, &api.PersonnelDraftData{}
	}
	return t.createRevision(original, p, same)
}

// createRevision 获权的原经办人方可重建材料引用。
func (t *approvalTicket) createRevision(original *ent.HcmRevision, p entryPayload, same bool) error {
	raw, err := t.revisionPayload(p)
	if err != nil {
		return err
	}
	v := t.Value
	// 按原经办人账号、绑定和自然人重新建稿。
	row, err := t.Tx.HcmRevision.Create().SetTenantID(original.TenantID).SetBookID(original.BookID).SetCaseID(original.CaseID).
		SetPreviousID(original.ID).SetRevisionNo(v.Number).SetOwnerMemberID(int64(v.Owner.MemberID)).SetOwnerBindingID(v.Owner.BindingID).
		SetSubjectKey(p.Store).SetFormKey(original.FormKey).SetFormVersion("1").SetApprovalState("DRAFT").SetPayload(raw).Save(t.ctx)
	if err != nil {
		return err
	}
	t.row, t.execution = row, nil
	if !same {
		return nil
	}
	return t.rebindMaterials(original)
}

// revisionPayload 资料更正重送保留原来源域，清空前稿审批进度及批准人。
func (t *approvalTicket) revisionPayload(p entryPayload) ([]byte, error) {
	if p.Profile == nil {
		return json.Marshal(p)
	}
	return json.Marshal(approvalPayload{entryPayload: p, SourceSystem: t.body.SourceSystem})
}

// rebindMaterials 仅批量增加引用，新旧修订均保留独立的归属凭据。
func (t *approvalTicket) rebindMaterials(old *ent.HcmRevision) error {
	e := entrySession{workSession: t.workSession}
	e.access.q.Tenant = old.TenantID
	rows, err := e.materialRefs(old.ID).All(t.ctx)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return t.noLegacyMaterials(old)
	}
	builders := make([]*ent.HcmFileRefCreate, 0, len(rows))
	// 循环只建立语句，统一提交。
	for _, row := range rows {
		b, err := t.rebindOriginal(row, old.OwnerBindingID)
		if err != nil {
			return err
		}
		builders = append(builders, b)
	}
	return t.Tx.HcmFileRef.CreateBulk(builders...).Exec(t.ctx)
}

// noLegacyMaterials 正式发单资料随新表单换版，历史代录稿仍须旧原件。
func (t *approvalTicket) noLegacyMaterials(old *ent.HcmRevision) error {
	if t.body.Issued != nil {
		return nil
	}
	return checkEmptyMaterials(old.FormKey)
}

// checkEmptyMaterials 异动和离职可只凭核准任职依据受理，入职等仍须原件。
func checkEmptyMaterials(form string) error {
	switch form {
	case "term", "secondment", "transfer", "exit", "profile":
		return nil
	}
	return ErrConflict
}

// rebindOriginal 同一段号的原件不允许更换来源或绑定。
func (t *approvalTicket) rebindOriginal(r *ent.HcmFileRef, owner int64) (*ent.HcmFileRefCreate, error) {
	var original per.MaterialRef
	ref := per.MaterialRef{Tenant: r.TenantID, Book: r.BookID, Revision: r.RevisionID, Binding: owner, File: r.FileID,
		Source: t.body.Key, SourceVersion: t.body.Version, FileVersion: r.FileVersion, Digest: r.ContentDigest}
	if json.Unmarshal(r.Coverage, &original) != nil || !ref.Matches(original) {
		return nil, ErrConflict
	}
	// 仅重建修订关联，原件内容保持不变。
	ref.Revision, ref.Binding = t.row.ID, t.Value.Owner.BindingID
	raw, err := json.Marshal(ref)
	if err != nil {
		return nil, err
	}
	return t.Tx.HcmFileRef.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(t.row.ID).SetFileID(r.FileID).
		SetFileVersion(r.FileVersion).SetSlotKey(r.SlotKey).SetContentDigest(r.ContentDigest).SetCoverage(raw), nil
}

// advanceDocket 已登记的原单撤回或退回时保留原审批终态，另开新修订。
func (t *approvalTicket) advanceDocket() error {
	if t.owners == nil {
		return nil
	}
	// 改期子单只推进自身状态，不自动开下一稿。
	if t.dateChild() {
		return t.advanceDateDocket()
	}
	row := t.owners.docket
	stage := t.nextDocketStage()
	// 退回和撤回须先重开原在办，再以原持锁版本推进。
	if t.Value.State == "RETURNED" || t.Value.State == "WITHDRAWN" {
		if err := t.reopenDocket(); err != nil {
			return err
		}
	}
	return t.moveDocket(row, stage)
}

// nextDocketStage 入职保留核对与到岗节点，其他表单退回或撤回后重新提交。
func (t *approvalTicket) nextDocketStage() string {
	stage := t.Value.State
	switch stage {
	case "RETURNED", "WITHDRAWN":
		if t.row.FormKey != "entry" {
			return "SUBMIT"
		}
		if stage == "WITHDRAWN" {
			return "VERIFY"
		}
	case "APPROVED":
		// 入职批准后还需等待真实到岗。
		if t.row.FormKey == "entry" {
			return "ARRIVAL"
		}
	}
	return stage
}

// moveDocket 条件更新防止锁内切错原稿或覆盖新经办。
func (t *approvalTicket) moveDocket(row *ent.HcmPerDocket, stage string) error {
	update := t.Tx.HcmPerDocket.UpdateOne(row).Where(d.Version(row.Version), d.RevisionID(row.RevisionID), d.OwnerEpoch(row.OwnerEpoch)).
		SetRevisionID(t.row.ID).SetStage(stage).AddVersion(1).SetUpdatedAt(t.Now)
	// 同名核对行绑定旧修订，换稿前关闭全组来源，旧原件链接也随池行失效。
	if row.RevisionID != t.row.ID && (row.Kind == "ENTRY" || row.Kind == "IDENTITY" && t.body.Profile != nil && t.body.Profile.Field == "NAME") {
		if err := t.reviseNameGroup(row, update); err != nil {
			return err
		}
	}
	return t.advanceEntryForm(row, update)
}

// reopenDocket 使用已核实的原经办身份建立后继，退回人不取得经办身份。
func (t *approvalTicket) reopenDocket() error {
	v := t.Value
	next, err := flow.Decide(v, flow.Decision{Action: "REVISE", Actor: v.Owner, Authorized: true, Number: v.Number, ExpectedVersion: v.Version, Generation: v.Generation})
	if err != nil {
		return err
	}
	t.Value = next
	return t.reviseEntry()
}

// legacyNameGroup 仅保留无新稿材料可重冻的旧已结组，正式发单和未决项仍随换稿失效。
func (t *approvalTicket) legacyNameGroup(d *ent.HcmPerDocket, rows []*ent.HcmPerReview) bool {
	var source struct{ Revision int64 }
	if d.Kind != "ENTRY" || t.body.Issued != nil || len(rows) == 0 || json.Unmarshal(d.Form, &source) != nil || source.Revision != 0 {
		return false
	}
	// 旧结论不授权新稿送审，接手须靠原核对人的身份判定回避和换代。
	for _, row := range rows {
		if row.State != "COMPLETED" || row.MatchEpoch == nil || *row.MatchEpoch != d.MatchEpoch {
			return false
		}
	}
	return true
}

// reviseNameGroup 有材料的新稿另冻查重依据，旧目录已结组在接手时重查。
func (t *approvalTicket) reviseNameGroup(row *ent.HcmPerDocket, update *ent.HcmPerDocketUpdateOne) error {
	in := nameRefreshInput{ticket: t, at: t.Now}
	rows, err := in.active(row)
	if err != nil {
		return err
	}
	// 两种换稿均立即关闭旧核对来源。
	if t.legacyNameGroup(row, rows) {
		return in.closeNameSources(row, nameReviewIDs(rows))
	}
	if err = in.expire(row, rows); err != nil {
		return err
	}
	if row.Kind == "IDENTITY" || len(rows) > 0 {
		update.AddMatchEpoch(1)
	}
	return nil
}
