// 重送建立新修订。保留原修订、原引用与永久不变的预留段号。
package directory

import (
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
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
	if !same {
		// 接手人须重新提供业务字段和私有材料，原件始终保留在旧修订。
		p.Owner, p.Data = t.Value.Owner.PersonKey, &api.PersonnelDraftData{}
	}
	return t.createRevision(original, p, same)
}

// createRevision 获权的原经办人方可重建材料引用。
func (t *approvalTicket) createRevision(original *ent.HcmRevision, p entryPayload, same bool) error {
	raw, err := json.Marshal(p)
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

// rebindMaterials 仅批量增加引用，新旧修订均保留独立的归属凭据。
func (t *approvalTicket) rebindMaterials(old *ent.HcmRevision) error {
	e := entrySession{workSession: t.workSession}
	e.access.q.Tenant = old.TenantID
	rows, err := e.materialRefs(old.ID).All(t.ctx)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return ErrConflict
	}
	builders := make([]*ent.HcmFileRefCreate, 0, len(rows))
	// 循环只建立语句，统一提交。
	for _, row := range rows {
		b, err := t.rebindOriginal(row)
		if err != nil {
			return err
		}
		builders = append(builders, b)
	}
	return t.Tx.HcmFileRef.CreateBulk(builders...).Exec(t.ctx)
}

// rebindOriginal 同一段号的原件不允许更换来源或绑定。
func (t *approvalTicket) rebindOriginal(r *ent.HcmFileRef) (*ent.HcmFileRefCreate, error) {
	var original per.MaterialRef
	ref := per.MaterialRef{Tenant: r.TenantID, Book: r.BookID, Revision: r.RevisionID, Binding: t.Value.Owner.BindingID, File: r.FileID,
		Source: t.body.Key, SourceVersion: t.body.Version, FileVersion: r.FileVersion, Digest: r.ContentDigest}
	if json.Unmarshal(r.Coverage, &original) != nil || !ref.Matches(original) {
		return nil, ErrConflict
	}
	// 仅重建修订关联，原件内容保持不变。
	ref.Revision = t.row.ID
	raw, err := json.Marshal(ref)
	if err != nil {
		return nil, err
	}
	return t.Tx.HcmFileRef.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(t.row.ID).SetFileID(r.FileID).
		SetFileVersion(r.FileVersion).SetSlotKey(r.SlotKey).SetContentDigest(r.ContentDigest).SetCoverage(raw), nil
}
