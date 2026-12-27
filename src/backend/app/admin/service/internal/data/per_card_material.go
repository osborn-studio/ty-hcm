// 换卡照片先归入换卡来源单据，提交在同一修订上补齐密封引用和识别依据。
package data

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	sc "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CardDraftQuery 按提交人授权和本次依据定位已归单的换卡来源单据。
type CardDraftQuery struct {
	Tenant, Book, Person int64
	OwnerMember          int64
	OwnerBinding         int64
	Basis                string
	Photo                int64
	Edition              int64
}

// FindCardDraft 返回照片所属的换卡草稿及当前原照定位，找不到时返回空而不是伪造新单。
func FindCardDraft(ctx context.Context, tx *ent.Tx, q CardDraftQuery) (*MaterialDraft, per.Original, error) {
	if tx == nil || q.Tenant <= 0 || q.Book <= 0 || q.Person <= 0 || q.OwnerMember <= 0 || q.OwnerBinding <= 0 ||
		!digestOK(q.Basis) || q.Photo <= 0 || q.Edition <= 0 {
		return nil, per.Original{}, roles.ErrInvalid
	}
	rows, err := tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.PersonID(q.Person), d.Kind("CARD"),
		d.Stage("CARD"), d.OwnerMember(q.OwnerMember), d.OwnerBindingID(q.OwnerBinding), d.BasisDigest(q.Basis)).
		Order(ent.Desc(d.FieldID)).All(ctx)
	if err != nil {
		return nil, per.Original{}, err
	}
	for _, doc := range rows {
		draft, err := loadMaterialDraft(ctx, tx, doc, "CARD", "card")
		if err != nil {
			continue
		}
		var form cardMaterialForm
		if json.Unmarshal(doc.Form, &form) != nil || form.Revision != doc.RevisionID || form.Card.ID != q.Photo ||
			form.Card.Edition != q.Edition || form.Card.Category != "BANK_CARD" {
			continue
		}
		if err = docPhotoBelongs(ctx, tx, doc, form.Card); err != nil {
			continue
		}
		return draft, form.Card, nil
	}
	return nil, per.Original{}, nil
}

// docPhotoBelongs 原件、密文与用途必须都指向同一换卡原单和本人。
func docPhotoBelongs(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, photo per.Original) error {
	asset, err := tx.HcmPerAsset.Query().Where(a.ID(photo.ID), a.TenantID(doc.TenantID), a.Edition(photo.Edition),
		a.Category("BANK_CARD"), a.SupersededAtIsNil()).Only(ctx)
	if err != nil {
		return roles.ErrConflict
	}
	secret, err := tx.HcmPerSecret.Query().Where(sc.TenantID(doc.TenantID), sc.ID(asset.SecretID), sc.UID(photo.UID),
		sc.Item("ASSET"), sc.CaseID(doc.CaseID), sc.CipherNotNil(), sc.PurgedAtIsNil(), sc.EraseState("OPEN")).Only(ctx)
	if err != nil {
		return roles.ErrConflict
	}
	if secret.PersonID == nil || *secret.PersonID != *doc.PersonID {
		return roles.ErrConflict
	}
	ok, err := tx.HcmPerRetention.Query().Where(u.TenantID(doc.TenantID), u.SecretID(secret.ID), u.BookID(doc.BookID),
		u.CaseID(doc.CaseID), u.CompanyKey(doc.CompanyKey), u.SubjectKey(doc.SubjectKey), u.ScopeKey(photo.Scope),
		u.State("OPEN"), u.ClosedAtIsNil()).Exist(ctx)
	if err != nil || !ok {
		return roles.ErrConflict
	}
	return nil
}

// CardForm 生成提交后办理稿使用的对比依据表单，供后台识别和核看共同复核。
func CardForm(revision int64, photo per.Original, card, name SecretRef, basis string) ([]byte, error) {
	cardLink, nameLink := card.Freeze(), name.Freeze()
	fields := map[per.PhotoField]Comparison{
		per.CardBank:   {Asset: photo.ID, Generation: 1, Value: cardLink, Scope: "card/change"},
		per.CardNumber: {Asset: photo.ID, Generation: 1, Value: cardLink, Scope: "card/change"},
		per.IDName:     {Asset: photo.ID, Generation: 1, Value: nameLink, Scope: "card/change/name"},
		per.CardHolder: {Asset: photo.ID, Generation: 1, Value: nameLink, Scope: "card/change/name"},
	}
	return json.Marshal(cardMaterialForm{comparisonForm: comparisonForm{Revision: revision, Card: photo, Fields: fields},
		Field: "CARD", Basis: basis})
}

// SubmitCardDraft 在原换卡草稿修订上更新冻结内容和待核行，关闭旧代后再开新代。
func SubmitCardDraft(ctx context.Context, tx *ent.Tx, draft MaterialDraft, in CardRevision, form []byte) (*ent.HcmPerReview, error) {
	if tx == nil || draft.Docket == nil || draft.Revision == nil || !in.valid() || len(form) == 0 {
		return nil, roles.ErrInvalid
	}
	docket := draft.Docket
	rev := draft.Revision
	if docket.TenantID != in.Tenant || docket.BookID != in.Book || docket.PersonID == nil || *docket.PersonID != in.Person ||
		docket.SubjectKey != in.Subject || docket.CompanyKey != in.Company || rev.FormKey != "card" || rev.ApprovalState != "DRAFT" {
		return nil, roles.ErrConflict
	}
	pending, err := tx.HcmPerReview.Query().Where(r.RevisionID(rev.ID), r.TenantID(in.Tenant), r.BookID(in.Book), r.Kind("CARD"),
		r.State("PENDING")).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if pending {
		return nil, roles.ErrConflict
	}
	body, err := json.Marshal(map[string]any{"field": "CARD", "card": in.Card.UID, "reason": in.Reason.UID,
		"basis": in.Basis, "scope_basis": in.ScopeBasis, "profile": in.Profile, "works": in.Works, "name": in.Name,
		"subject": in.Subject, "submitter": in.Submitter, "photo": in.Photo, "edition": in.Edition})
	if err != nil {
		return nil, err
	}
	if err = tx.HcmRevision.UpdateOneID(rev.ID).Where(rv.Version(rev.Version)).SetPayload(body).SetOwnerMemberID(int64(in.Member)).
		SetOwnerBindingID(in.Binding).AddVersion(1).Exec(ctx); err != nil {
		return nil, err
	}
	next, err := tx.HcmPerDocket.UpdateOne(docket).Where(d.Version(docket.Version), d.RevisionID(docket.RevisionID)).SetBasisDigest(in.Basis).
		SetForm(form).SetOwnerMember(int64(in.Member)).SetOwnerBindingID(in.Binding).AddVersion(1).Save(ctx)
	if err != nil {
		return nil, err
	}
	// 新代待核与原单排他、参与人同事务落库；同主体企业只允许一笔在办。
	if err = perstore.ReserveDocket(ctx, tx, next); err != nil {
		return nil, err
	}
	actor := flow.Actor{MemberID: in.Member, BindingID: in.Binding, PersonKey: in.ActorKey}
	if err = (perstore.DocketParticipant{Docket: next, CommandID: in.Command, Role: "HANDLER", Actor: actor}).Add(ctx, tx); err != nil {
		return nil, err
	}
	gen, err := nextCardGeneration(ctx, tx, rev.ID)
	if err != nil {
		return nil, err
	}
	row, err := tx.HcmPerReview.Create().SetTenantID(in.Tenant).SetBookID(in.Book).SetRevisionID(rev.ID).SetKind("CARD").
		SetObjectKey(fmt.Sprintf("card:%d", in.Person)).SetMemberID(int64(in.Member)).SetBindingID(in.Binding).SetActorKey(in.ActorKey).
		SetCommandID(in.Command).SetGeneration(gen).SetState("PENDING").SetBasisDigest(in.Basis).SetSetDigest(in.Basis).Save(ctx)
	if err != nil {
		return nil, err
	}
	return row, nil
}

// nextCardGeneration 同一修订的旧代只留档，下一笔从最大代次继续递增。
func nextCardGeneration(ctx context.Context, tx *ent.Tx, revision int64) (int32, error) {
	rows, err := tx.HcmPerReview.Query().Where(r.RevisionID(revision), r.Kind("CARD")).All(ctx)
	if err != nil {
		return 0, err
	}
	var max int32
	for _, row := range rows {
		if row.Generation > max {
			max = row.Generation
		}
	}
	return max + 1, nil
}
