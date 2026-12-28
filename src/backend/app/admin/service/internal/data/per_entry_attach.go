// 归单先登记本版照片引用，只有本人或代录签署后才形成可以送审的原件集合。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// entryPictures 照片槽位不含银行卡或证件原值。
type entryPictures map[string]per.Original

// pictures 从原单取当前照片，禁止将旧修订的已签署清单直接当作新归单。
func pictures(doc *ent.HcmPerDocket) (entryPictures, map[string]json.RawMessage, error) {
	var form map[string]json.RawMessage
	files := entryPictures{}
	if json.Unmarshal(doc.Form, &form) != nil || form == nil {
		return nil, nil, roles.ErrConflict
	}
	if raw := form["pictures"]; raw != nil && (json.Unmarshal(raw, &files) != nil || files == nil) {
		return nil, nil, roles.ErrConflict
	}
	return files, form, nil
}

// bind 新原件和旧版失效均在归单回调的同一事务完成。
func (u EntryUpload) bind(ctx context.Context, tx *ent.Tx, asset UploadedAsset) error {
	doc, err := u.self.Page.current(ctx, tx, u.self.Actor)
	if err != nil {
		return err
	}
	files, form, err := pictures(doc)
	if err != nil {
		return err
	}
	// 槽位按类别及顺序区分，换图不能覆盖同槽的旧版本。
	key := fmt.Sprintf("%s/%d", u.plan.Category, u.plan.Sequence)
	if err = u.replace(ctx, tx, files[key]); err != nil {
		return err
	}
	files[key] = u.original(asset)
	// 登记表和其他材料同时登记字段引用，核验查看凭此定位当前原件。
	if err = u.fieldRef(form, asset); err != nil {
		return err
	}
	return u.finishBind(ctx, tx, doc, entryAttachments{files, form})
}

// entryAttachments 暂存同一份待签署的引用和上传槽位。
type entryAttachments struct {
	files entryPictures              // 当前上传集合
	form  map[string]json.RawMessage // 原登记
}

// finishBind 仅在撤用旧件并更新字段后发布新稿。
func (u EntryUpload) finishBind(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, a entryAttachments) error {
	raw, err := a.files.staged(a.form)
	if err != nil {
		return err
	}
	return u.publish(ctx, tx, doc, raw)
}

// publish 不修改填写代，由本人重新打开新版原单后再签署。
func (u EntryUpload) publish(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, raw []byte) error {
	next, err := tx.HcmPerDocket.UpdateOne(doc).Where(d.Version(doc.Version), d.FillEpoch(doc.FillEpoch), d.RevisionID(doc.RevisionID)).
		SetForm(raw).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	cmd, err := u.command(ctx, tx)
	if err != nil {
		return err
	}
	return entryAudit(ctx, tx, cmd, next)
}

// replace 同一槽位只能向后增加一版，不能把旧原件从另一原单搬来撤用。
func (u EntryUpload) replace(ctx context.Context, tx *ent.Tx, old per.Original) error {
	p := u.plan
	if p.Edition != old.Edition+1 {
		return roles.ErrConflict
	}
	if old.ID == 0 {
		return nil
	}
	n, err := tx.HcmPerAsset.Update().Where(a.ID(old.ID), a.TenantID(p.Tenant), a.Edition(old.Edition), a.SecretID(old.Secret),
		a.Category(p.Category), a.Seq(p.Sequence), a.SupersededAtIsNil()).SetSupersededAt(time.Now().UTC()).AddVersion(1).Save(ctx)
	if err == nil && n != 1 {
		return roles.ErrConflict
	}
	return err
}

// fieldRef 仅给登记表和其他材料写入当前原件引用及版本。
func (u EntryUpload) fieldRef(form map[string]json.RawMessage, a UploadedAsset) error {
	field := materialField(u.plan.Category)
	if field == "" {
		return nil
	}
	fields := map[string]FormValue{}
	if raw := form["fields"]; raw != nil && json.Unmarshal(raw, &fields) != nil {
		return roles.ErrConflict
	}
	// 以本次上传版本为准，旧引用不跨版本沿用。
	fields[field] = FormValue{Ref: a.ID, Edition: a.Edition, Source: "SELF"}
	raw, err := json.Marshal(fields)
	if err != nil {
		return roles.ErrConflict
	}
	form["fields"] = raw
	return nil
}

// materialField 将两类材料槽位映射到业务字段键。
func materialField(category string) string {
	switch category {
	case per.CategoryEntryForm:
		return "registration"
	case per.CategoryOther:
		return "materials"
	}
	return ""
}

// staged 换件后原有清单不能进入审批，保留旧比较代供重签时逐项核对。
func (files entryPictures) staged(form map[string]json.RawMessage) ([]byte, error) {
	raw, err := json.Marshal(files)
	if err != nil {
		return nil, err
	}
	form["pictures"] = raw
	delete(form, "originals")
	delete(form, "card")
	delete(form, "cards")
	delete(form, "truth")
	return json.Marshal(form)
}

// entryAudit 事件与原单变更只记录本次版本引用，不复制材料、引用清单和密封前内容。
func entryAudit(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, doc *ent.HcmPerDocket) error {
	event, err := tx.HcmEvent.Create().SetTenantID(doc.TenantID).SetBookID(doc.BookID).SetCommandID(cmd.ID).SetTraceID(cmd.TraceID).
		SetActorKey(cmd.ActorKey).SetObjectKey(cmd.ObjectKey).SetEventCode(cmd.ActionCode).SetPreviousVersion(doc.Version - 1).SetNewVersion(doc.Version).
		SetOutcome(cmd.Outcome).SetDetails([]byte("{}")).Save(ctx)
	if err != nil {
		return err
	}
	before := fmt.Sprintf("docket:%d:%d", doc.ID, doc.Version-1)
	after := fmt.Sprintf("docket:%d:%d", doc.ID, doc.Version)
	return tx.HcmPerChange.Create().SetTenantID(doc.TenantID).SetBookID(doc.BookID).SetCommandID(cmd.ID).SetEventID(event.ID).SetRevisionID(doc.RevisionID).
		SetObjectKind("DOCKET").SetObjectID(doc.ID).SetObjectVersion(doc.Version).SetBeforeRef(before).SetAfterRef(after).Exec(ctx)
}
