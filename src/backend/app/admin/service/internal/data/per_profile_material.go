// 资料上传的来源单据、密文引用和归单写回集中在本文件，换卡与资料更正共用。
package data

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	ex "go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// MaterialDraftQuery 一次上传的已核来源单据信息，不接受页面正文或权限结论。
type MaterialDraftQuery struct {
	Tenant       int64
	Book         int64
	Person       int64
	OwnerMember  int64
	OwnerBinding int64
	OwnerEpoch   int64
	Purpose      string
	Subject      string
	Company      string
	Org          int64
	Basis        string
	At           time.Time
}

// MaterialDraft 上传材料的来源原单和草稿修订，提交时在同一原单上继续。
type MaterialDraft struct {
	CaseID     int64
	RevisionID int64
	Docket     *ent.HcmPerDocket
	Revision   *ent.HcmRevision
	Purpose    string
}

// materialKinds 换卡沿用 CARD 办理稿，资料更正使用独立 IDENTITY 草稿。
func materialKinds(purpose string) (kind, formKey, stage string, ok bool) {
	switch purpose {
	case "CARD":
		return "CARD", "card", "CARD", true
	case "NAME", "ID":
		return "IDENTITY", "profile", "DRAFT", true
	}
	return "", "", "", false
}

// EnsureProfileMaterialDraft 复用同一经办与依据的草稿，存在在办换卡时返回原办理稿。
func EnsureProfileMaterialDraft(ctx context.Context, tx *ent.Tx, q MaterialDraftQuery) (*MaterialDraft, error) {
	kind, formKey, stage, ok := materialKinds(q.Purpose)
	if tx == nil || !ok || q.Tenant <= 0 || q.Book <= 0 || q.Person <= 0 || q.OwnerMember <= 0 || q.OwnerBinding <= 0 ||
		q.Subject == "" || q.Company == "" || !digestOK(q.Basis) || q.At.IsZero() {
		return nil, roles.ErrInvalid
	}
	rows, err := tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.PersonID(q.Person),
		d.SubjectKey(q.Subject), d.CompanyKey(q.Company), d.Kind(kind), d.Stage(stage), d.OwnerMember(q.OwnerMember),
		d.OwnerBindingID(q.OwnerBinding), d.BasisDigest(q.Basis)).Order(ent.Desc(d.FieldID)).Limit(10).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		// 姓名与证件各自使用独立草稿，不能仅按 KIND 合并。
		if q.Purpose != "CARD" {
			var f profileMaterialForm
			if json.Unmarshal(row.Form, &f) != nil || (f.Purpose != q.Purpose && f.Field != q.Purpose) {
				continue
			}
		}
		return loadMaterialDraft(ctx, tx, row, q.Purpose, formKey)
	}
	row, err := tx.HcmCase.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetBusinessCode("PER").
		SetObjectKey(rand.Text()).SetCompanyKey(q.Company).SetCurrentNo(1).Save(ctx)
	if err != nil {
		return nil, err
	}
	raw := []byte(`{}`)
	if q.Purpose != "CARD" {
		form, err := json.Marshal(profileMaterialForm{Field: q.Purpose, Purpose: q.Purpose, Basis: q.Basis})
		if err != nil {
			return nil, err
		}
		raw = form
	}
	rev, err := tx.HcmRevision.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetCaseID(row.ID).SetRevisionNo(1).
		SetFormKey(formKey).SetFormVersion("1").SetSubjectKey(q.Subject).SetOwnerMemberID(q.OwnerMember).
		SetOwnerBindingID(q.OwnerBinding).SetPayload(raw).SetApprovalState("DRAFT").Save(ctx)
	if err != nil {
		return nil, err
	}
	form, err := json.Marshal(map[string]any{"field": q.Purpose, "basis": q.Basis})
	if err != nil {
		return nil, err
	}
	doc, err := tx.HcmPerDocket.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetCaseID(row.ID).SetRootCaseID(row.ID).
		SetRevisionID(rev.ID).SetKind(kind).SetSubjectKey(q.Subject).SetCompanyKey(q.Company).SetOrgID(q.Org).
		SetPersonID(q.Person).SetOwnerMember(q.OwnerMember).SetOwnerBindingID(q.OwnerBinding).SetOwnerEpoch(1).SetMatchEpoch(1).
		SetStage(stage).SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(q.Basis).SetForm(form).Save(ctx)
	if err != nil {
		return nil, err
	}
	return &MaterialDraft{CaseID: row.ID, RevisionID: rev.ID, Docket: doc, Revision: rev, Purpose: q.Purpose}, nil
}

// loadMaterialDraft 校验草稿原单与修订一致且仍为当前版本。
func loadMaterialDraft(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, purpose, formKey string) (*MaterialDraft, error) {
	if tx == nil || doc == nil {
		return nil, roles.ErrInvalid
	}
	rev, err := tx.HcmRevision.Query().Where(rv.ID(doc.RevisionID), rv.TenantID(doc.TenantID), rv.BookID(doc.BookID),
		rv.CaseID(doc.CaseID), rv.FormKey(formKey), rv.SubjectKey(doc.SubjectKey)).Only(ctx)
	if err != nil {
		return nil, err
	}
	return &MaterialDraft{CaseID: doc.CaseID, RevisionID: rev.ID, Docket: doc, Revision: rev, Purpose: purpose}, nil
}

// LoadProfileMaterialDraft 按上传命令读取已受理的来源单据与修订。
func LoadProfileMaterialDraft(ctx context.Context, tx *ent.Tx, tenant, book int64, cmd *ent.HcmCommand, purpose string) (*MaterialDraft, error) {
	_, formKey, _, ok := materialKinds(purpose)
	if tx == nil || cmd == nil || !ok || cmd.TenantID != tenant || (cmd.BookID != nil && *cmd.BookID != book) {
		return nil, roles.ErrInvalid
	}
	ref, err := parseMaterialRef(cmd.ResultRef)
	if err != nil || ref.CaseID <= 0 || ref.RevisionID <= 0 {
		return nil, roles.ErrInvalid
	}
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(tenant), d.BookID(book), d.CaseID(ref.CaseID), d.RevisionID(ref.RevisionID)).Only(ctx)
	if err != nil {
		return nil, err
	}
	return loadMaterialDraft(ctx, tx, doc, purpose, formKey)
}

// MaterialResultRef 上传命令结果引用中的来源原单、修订和已归单原件定位。
type MaterialResultRef struct {
	CaseID     int64
	RevisionID int64
	AssetID    int64
	Edition    int64
	Attached   bool
}

// ParseMaterialResultRef 解析受控结果引用，格式不符时拒绝，不能猜测原件号。
func ParseMaterialResultRef(raw string) (MaterialResultRef, error) { return parseMaterialRef(raw) }

// parseMaterialRef 只接受服务端生成的 case/rev/asset 编号序列。
func parseMaterialRef(raw string) (MaterialResultRef, error) {
	var out MaterialResultRef
	var rev, asset, edition int64
	if _, err := fmt.Sscanf(raw, "case:%d:rev:%d:asset:%d:%d", &out.CaseID, &rev, &asset, &edition); err == nil && asset > 0 && edition > 0 {
		out.RevisionID, out.AssetID, out.Edition, out.Attached = rev, asset, edition, true
		return out, nil
	}
	if _, err := fmt.Sscanf(raw, "case:%d:rev:%d", &out.CaseID, &rev); err == nil && out.CaseID > 0 && rev > 0 {
		out.RevisionID = rev
		return out, nil
	}
	return MaterialResultRef{}, roles.ErrInvalid
}

// materialForm 资料更正草稿只记录字段、依据和已归单材料定位。
type profileMaterialForm struct {
	Field     string                `json:"field"`
	Purpose   string                `json:"purpose,omitempty"`
	Basis     string                `json:"basis,omitempty"`
	Materials []profileMaterialSlot `json:"materials,omitempty"`
}

// materialSlot 同一资料页按槽位与序号保存最新原件定位。
type profileMaterialSlot struct {
	Category string       `json:"category"`
	Sequence int32        `json:"sequence"`
	Original per.Original `json:"original"`
}

// cardMaterialForm 换卡办理稿同时兼容识别依据的 comparisonForm 字段。
type cardMaterialForm struct {
	comparisonForm
	Field string `json:"field"`
	Basis string `json:"basis"`
}

// BindProfileMaterial 锁内归单：撤用旧版、写回草稿并记录命令结果引用。
func BindProfileMaterial(ctx context.Context, tx *ent.Tx, draft MaterialDraft, p UploadPlan, use SecretUse, x UploadedAsset, at time.Time) error {
	if tx == nil || draft.Docket == nil || draft.Revision == nil || x.ID <= 0 || p.Command <= 0 || at.IsZero() {
		return roles.ErrInvalid
	}
	original := per.Original{ID: x.ID, Edition: x.Edition, Secret: x.Ref.ID, UID: x.Ref.UID, Category: x.Category, Scope: use.Scope}
	doc := draft.Docket
	if draft.Purpose == "CARD" {
		return bindCardMaterial(ctx, tx, doc, draft, p, original, use, at)
	}
	return bindIdentityMaterial(ctx, tx, doc, draft, p, original, use, at)
}

// bindCardMaterial 同一换卡草稿只允许向后换一版照片；换照使在办核对立即作废。
func bindCardMaterial(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, draft MaterialDraft, p UploadPlan, original per.Original, use SecretUse, at time.Time) error {
	var old comparisonForm
	if json.Unmarshal(doc.Form, &old) != nil {
		old = comparisonForm{}
	}
	if p.Edition != old.Card.Edition+1 || (old.Card.ID > 0 && old.Card.Edition+1 != p.Edition) {
		return roles.ErrConflict
	}
	if err := supersedeMaterial(ctx, tx, p, old.Card, at); err != nil {
		return err
	}
	reviewed, err := tx.HcmPerReview.Query().Where(r.RevisionID(draft.RevisionID), r.TenantID(doc.TenantID), r.BookID(doc.BookID), r.Kind("CARD")).Exist(ctx)
	if err != nil {
		return err
	}
	if err = invalidateStaleCardReview(ctx, tx, doc, draft.RevisionID, at); err != nil {
		return err
	}
	if !reviewed {
		body := map[string]any{}
		if raw, err := json.Marshal(draft.Revision.Payload); err == nil {
			_ = json.Unmarshal(raw, &body)
		}
		body["field"], body["basis"], body["photo"], body["edition"] = "CARD", doc.BasisDigest, original.ID, original.Edition
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		if err = tx.HcmRevision.UpdateOneID(draft.RevisionID).Where(rv.Version(draft.Revision.Version)).SetPayload(payload).AddVersion(1).Exec(ctx); err != nil {
			return err
		}
	}
	// 旧修订保留提交时的照片版本，换照只改当前办理稿原照。
	form, err := json.Marshal(cardMaterialForm{comparisonForm: comparisonForm{Revision: draft.RevisionID, Originals: old.Originals,
		Card: original, Fields: old.Fields}, Field: "CARD", Basis: doc.BasisDigest})
	if err != nil {
		return err
	}
	next, err := tx.HcmPerDocket.UpdateOne(doc).Where(d.Version(doc.Version), d.RevisionID(doc.RevisionID)).
		SetForm(form).AddVersion(1).Save(ctx)
	if err == nil {
		doc.Version = next.Version
	}
	if err != nil {
		return err
	}
	return markMaterialAttached(ctx, tx, p, draft.CaseID, draft.RevisionID, original)
}

// invalidateStaleCardReview 照片被替换后旧核对整代失效，来源池与排他同步关闭。
func invalidateStaleCardReview(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, revision int64, at time.Time) error {
	rows, err := tx.HcmPerReview.Query().Where(r.RevisionID(revision), r.TenantID(doc.TenantID), r.BookID(doc.BookID),
		r.Kind("CARD"), r.State("PENDING")).All(ctx)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	for _, row := range rows {
		claim := ReviewClaim{ID: row.ID, Book: row.BookID, Generation: row.Generation}
		if err = claim.CloseReviewPool(ctx, tx, row.TenantID, at); err != nil {
			return err
		}
		n, err := tx.HcmPerReview.Update().Where(r.ID(row.ID), r.TenantID(row.TenantID), r.BookID(row.BookID), r.Kind("CARD"),
			r.State("PENDING"), r.Generation(row.Generation), r.Version(row.Version)).ClearProofID().ClearPhotoState().ClearSourceKey().
			SetState("INVALID").SetUpdatedAt(at).AddVersion(1).Save(ctx)
		if err == nil && n != 1 {
			return roles.ErrConflict
		}
		if err != nil {
			return err
		}
	}
	_, err = tx.HcmPerExclusion.Update().Where(ex.CaseID(doc.CaseID), ex.RevisionID(doc.RevisionID), ex.Kind("CARD"),
		ex.ClosedAtIsNil()).SetClosedAt(at).AddVersion(1).Save(ctx)
	return err
}

// bindIdentityMaterial 资料更正草稿按类别与序号保存最新材料，旧版只标记被替代。
func bindIdentityMaterial(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, draft MaterialDraft, p UploadPlan, original per.Original, use SecretUse, at time.Time) error {
	var form profileMaterialForm
	if err := json.Unmarshal(doc.Form, &form); err != nil {
		form = profileMaterialForm{Field: draft.Purpose, Purpose: draft.Purpose}
	}
	form.Basis = doc.BasisDigest
	var previous per.Original
	for i := range form.Materials {
		if form.Materials[i].Category == p.Category && form.Materials[i].Sequence == p.Sequence {
			previous = form.Materials[i].Original
			if p.Edition != previous.Edition+1 {
				return roles.ErrConflict
			}
			form.Materials[i].Original = original
			break
		}
	}
	if previous.ID == 0 {
		if p.Edition != 1 {
			return roles.ErrConflict
		}
		form.Materials = append(form.Materials, profileMaterialSlot{Category: p.Category, Sequence: p.Sequence, Original: original})
	}
	if err := supersedeMaterial(ctx, tx, p, previous, at); err != nil {
		return err
	}
	raw, err := json.Marshal(form)
	if err != nil {
		return err
	}
	next, err := tx.HcmPerDocket.UpdateOne(doc).Where(d.Version(doc.Version), d.RevisionID(doc.RevisionID)).
		SetForm(raw).AddVersion(1).Save(ctx)
	if err == nil {
		doc.Version = next.Version
	}
	if err != nil {
		return err
	}
	return markMaterialAttached(ctx, tx, p, draft.CaseID, draft.RevisionID, original)
}

// supersedeMaterial 只撤用本槽位上一版原件，不能跨原单搬运。
func supersedeMaterial(ctx context.Context, tx *ent.Tx, p UploadPlan, old per.Original, at time.Time) error {
	if old.ID == 0 {
		return nil
	}
	if p.Category == "BANK_CARD" && p.Edition != old.Edition+1 {
		return roles.ErrConflict
	}
	n, err := tx.HcmPerAsset.Update().Where(a.ID(old.ID), a.TenantID(p.Tenant), a.Edition(old.Edition), a.SecretID(old.Secret),
		a.Category(p.Category), a.Seq(p.Sequence), a.SupersededAtIsNil()).SetSupersededAt(at).AddVersion(1).Save(ctx)
	if err == nil && n != 1 {
		return roles.ErrConflict
	}
	return err
}

// markMaterialAttached 在命令回执记录来源单据与已归单原件定位，供断网重试回读。
func markMaterialAttached(ctx context.Context, tx *ent.Tx, p UploadPlan, caseID, revision int64, original per.Original) error {
	ref := fmt.Sprintf("case:%d:rev:%d:asset:%d:%d", caseID, revision, original.ID, original.Edition)
	_, err := tx.HcmCommand.UpdateOneID(p.Command).SetResultRef(ref).Save(ctx)
	return err
}

// ProfileMaterialRef 返回资料更正提交需要的已归单材料密文定位。
type ProfileMaterialRef struct {
	Tenant     int64
	Book       int64
	CaseID     int64
	RevisionID int64
	AssetID    int64
	Edition    int64
	SecretID   int64
	SecretUID  string
	Category   string
	Purpose    string
	Scope      string
	Person     int64
	Subject    string
	Company    string
}

// MaterialRef 按原件号与版次复核密文、来源原单和用途，缺任何一项均拒绝。
func MaterialRef(ctx context.Context, db *ent.Client, tenant, assetID, edition int64) (ProfileMaterialRef, error) {
	if db == nil || tenant <= 0 || assetID <= 0 || edition <= 0 {
		return ProfileMaterialRef{}, roles.ErrInvalid
	}
	row, err := db.HcmPerAsset.Query().Where(a.TenantID(tenant), a.ID(assetID), a.Edition(edition), a.SupersededAtIsNil()).Only(ctx)
	if err != nil {
		return ProfileMaterialRef{}, err
	}
	secret, err := db.HcmPerSecret.Query().Where(s.TenantID(tenant), s.ID(row.SecretID), s.Item("ASSET"), s.CaseIDNotNil()).Only(ctx)
	if err != nil {
		return ProfileMaterialRef{}, err
	}
	if secret.CaseID == nil {
		return ProfileMaterialRef{}, roles.ErrInvalid
	}
	ret, err := db.HcmPerRetention.Query().Where(u.TenantID(tenant), u.SecretID(secret.ID), u.CaseID(*secret.CaseID), u.State("OPEN"), u.ClosedAtIsNil()).Only(ctx)
	if err != nil {
		return ProfileMaterialRef{}, err
	}
	doc, err := db.HcmPerDocket.Query().Where(d.TenantID(tenant), d.CaseID(*secret.CaseID)).Only(ctx)
	if err != nil {
		return ProfileMaterialRef{}, err
	}
	if doc.PersonID == nil {
		return ProfileMaterialRef{}, roles.ErrInvalid
	}
	purpose := "CARD"
	if doc.Kind != "CARD" {
		var f profileMaterialForm
		if json.Unmarshal(doc.Form, &f) == nil && f.Purpose != "" {
			purpose = f.Purpose
		} else {
			purpose = "NAME"
		}
	}
	return ProfileMaterialRef{Tenant: tenant, Book: doc.BookID, CaseID: doc.CaseID, RevisionID: doc.RevisionID, AssetID: row.ID,
		Edition: row.Edition, SecretID: secret.ID, SecretUID: secret.UID, Category: row.Category, Purpose: purpose,
		Scope: ret.ScopeKey, Person: *doc.PersonID, Subject: doc.SubjectKey, Company: doc.CompanyKey}, nil
}
