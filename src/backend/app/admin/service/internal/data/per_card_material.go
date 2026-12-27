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

// cardDraftMatch 一张换卡草稿命中原件的定位结果。
type cardDraftMatch struct {
	Draft *MaterialDraft
	Photo per.Original
	OK    bool
}

// FindCardDraft 返回照片所属的换卡草稿及当前原照定位，找不到时返回空。
func FindCardDraft(ctx context.Context, tx *ent.Tx, q CardDraftQuery) (*MaterialDraft, per.Original, error) {
	if tx == nil || !validCardDraftQuery(q) {
		return nil, per.Original{}, roles.ErrInvalid
	}
	// 按提交人与本次依据缩小草稿范围，不跨笔复用旧申请。
	rows, err := cardDraftDocs(ctx, tx, q)
	if err != nil {
		return nil, per.Original{}, err
	}
	// 只有原照版本和归属都匹配的草稿才能接续提交。
	for _, doc := range rows {
		m, err := matchCardDraft(ctx, tx, doc, q)
		if err != nil {
			return nil, per.Original{}, err
		}
		if m.OK {
			return m.Draft, m.Photo, nil
		}
	}
	return nil, per.Original{}, nil
}

// validCardDraftQuery 提交依据、本人、经办和原件版号缺一不可。
func validCardDraftQuery(q CardDraftQuery) bool {
	return q.Tenant > 0 && q.Book > 0 && q.Person > 0 && q.OwnerMember > 0 && q.OwnerBinding > 0 &&
		digestOK(q.Basis) && q.Photo > 0 && q.Edition > 0
}

// cardDraftDocs 读取同一经办、本人和依据下的换卡草稿，最新在前。
func cardDraftDocs(ctx context.Context, tx *ent.Tx, q CardDraftQuery) ([]*ent.HcmPerDocket, error) {
	return tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.PersonID(q.Person), d.Kind("CARD"),
		d.Stage("CARD"), d.OwnerMember(q.OwnerMember), d.OwnerBindingID(q.OwnerBinding), d.BasisDigest(q.Basis)).
		Order(ent.Desc(d.FieldID)).All(ctx)
}

// matchCardDraft 核对草稿修订、当前原照和原件归属后返回接续定位。
func matchCardDraft(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, q CardDraftQuery) (cardDraftMatch, error) {
	draft, err := loadMaterialDraft(ctx, tx, doc, "CARD")
	if err != nil {
		return cardDraftMatch{}, nil
	}
	// 办理稿表单必须仍指向本次请求的原件版本。
	var form cardMaterialForm
	if json.Unmarshal(doc.Form, &form) != nil || form.Revision != doc.RevisionID || form.Card.ID != q.Photo ||
		form.Card.Edition != q.Edition || form.Card.Category != "BANK_CARD" {
		return cardDraftMatch{}, nil
	}
	// 正式原件和用途仍归本换卡原单与本人。
	if err = docPhotoBelongs(ctx, tx, doc, form.Card); err != nil {
		return cardDraftMatch{}, nil
	}
	return cardDraftMatch{Draft: draft, Photo: form.Card, OK: true}, nil
}

// docPhotoBelongs 原件、密文与用途必须都指向同一换卡原单和本人。
func docPhotoBelongs(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, photo per.Original) error {
	asset, secret, err := cardPhotoSecret(ctx, tx, doc, photo)
	if err != nil {
		return err
	}
	// 照片密文只能属于本换卡原单的本人。
	if secret.PersonID == nil || doc.PersonID == nil || *secret.PersonID != *doc.PersonID {
		return roles.ErrConflict
	}
	// 留存用途必须与当前照片槽位、公司和主体完全一致。
	return cardPhotoRetention(ctx, tx, cardPhotoRef{doc: doc, photo: photo, asset: asset})
}

// cardPhotoSecret 读取未替代照片及其归单密文。
func cardPhotoSecret(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, photo per.Original) (*ent.HcmPerAsset, *ent.HcmPerSecret, error) {
	asset, err := tx.HcmPerAsset.Query().Where(a.ID(photo.ID), a.TenantID(doc.TenantID), a.Edition(photo.Edition),
		a.Category("BANK_CARD"), a.SupersededAtIsNil()).Only(ctx)
	if err != nil {
		return nil, nil, roles.ErrConflict
	}
	// 密文行必须同样未清除且属于本次换卡原单。
	secret, err := tx.HcmPerSecret.Query().Where(sc.TenantID(doc.TenantID), sc.ID(asset.SecretID), sc.UID(photo.UID),
		sc.Item("ASSET"), sc.CaseID(doc.CaseID), sc.CipherNotNil(), sc.PurgedAtIsNil(), sc.EraseState("OPEN")).Only(ctx)
	if err != nil {
		return nil, nil, roles.ErrConflict
	}
	return asset, secret, nil
}

// cardPhotoRef 复核照片留存用途所需的已锁行。
type cardPhotoRef struct {
	doc   *ent.HcmPerDocket
	photo per.Original
	asset *ent.HcmPerAsset
}

// cardPhotoRetention 复核照片用途未封闭且账套、公司、主体和范围一致。
func cardPhotoRetention(ctx context.Context, tx *ent.Tx, q cardPhotoRef) error {
	ok, err := tx.HcmPerRetention.Query().Where(u.TenantID(q.doc.TenantID), u.SecretID(q.asset.SecretID), u.BookID(q.doc.BookID),
		u.CaseID(q.doc.CaseID), u.CompanyKey(q.doc.CompanyKey), u.SubjectKey(q.doc.SubjectKey), u.ScopeKey(q.photo.Scope),
		u.State("OPEN"), u.ClosedAtIsNil()).Exist(ctx)
	if err != nil || !ok {
		return roles.ErrConflict
	}
	return nil
}

// CardFormInput 提交后办理稿使用的对比依据输入。
type CardFormInput struct {
	Revision int64
	Photo    per.Original
	Card     SecretRef
	Name     SecretRef
	Basis    string
}

// CardForm 生成提交后办理稿使用的对比依据表单，供后台识别和核看共同复核。
func CardForm(in CardFormInput) ([]byte, error) {
	cardLink, nameLink := in.Card.Freeze(), in.Name.Freeze()
	// 卡面三项与证件姓名共用受控引用，不允许从请求另取对照值。
	fields := map[per.PhotoField]Comparison{
		per.CardBank:   {Asset: in.Photo.ID, Generation: 1, Value: cardLink, Scope: "card/change"},
		per.CardNumber: {Asset: in.Photo.ID, Generation: 1, Value: cardLink, Scope: "card/change"},
		per.IDName:     {Asset: in.Photo.ID, Generation: 1, Value: nameLink, Scope: "card/change/name"},
		per.CardHolder: {Asset: in.Photo.ID, Generation: 1, Value: nameLink, Scope: "card/change/name"},
	}
	return json.Marshal(cardMaterialForm{comparisonForm: comparisonForm{Revision: in.Revision, Card: in.Photo, Fields: fields},
		Field: "CARD", Basis: in.Basis})
}

// CardDraftSubmit 提交时沿用换卡草稿并冻结本次整卡与依据。
type CardDraftSubmit struct {
	Draft  MaterialDraft
	Change CardRevision
	Form   []byte
}

// SubmitCardDraft 在原换卡草稿修订上更新冻结内容和待核行，关闭旧代后再开新代。
func SubmitCardDraft(ctx context.Context, tx *ent.Tx, q CardDraftSubmit) (*ent.HcmPerReview, error) {
	if tx == nil || !validCardDraftSubmit(q) {
		return nil, roles.ErrInvalid
	}
	// 同一修订只允许一笔待核，旧代已由换照事务收回。
	if err := ensureNoPendingCard(ctx, tx, q); err != nil {
		return nil, err
	}
	// 冻结修订正文后更新办理稿并登记新代待核。
	if err := writeCardRevision(ctx, tx, q); err != nil {
		return nil, err
	}
	doc, err := publishCardDocket(ctx, tx, q)
	if err != nil {
		return nil, err
	}
	// 新代待核与原单排他、参与人同事务落库。
	if err = recordCardDraftUse(ctx, tx, doc, q.Change); err != nil {
		return nil, err
	}
	return newCardDraftReview(ctx, tx, q.Draft.RevisionID, q.Change)
}

// validCardDraftSubmit 草稿、提交内容和对比表单必须完整一致。
func validCardDraftSubmit(q CardDraftSubmit) bool {
	draft, in := q.Draft, q.Change
	if draft.Docket == nil || draft.Revision == nil || !in.valid() || len(q.Form) == 0 {
		return false
	}
	// 原单仍须指向同一主体、公司、草稿修订和表单。
	docket := draft.Docket
	return docket.TenantID == in.Tenant && docket.BookID == in.Book && docket.PersonID != nil && *docket.PersonID == in.Person &&
		docket.SubjectKey == in.Subject && docket.CompanyKey == in.Company && draft.Revision.FormKey == "card" && draft.Revision.ApprovalState == "DRAFT"
}

// ensureNoPendingCard 同一修订已有待核时不再生成第二笔。
func ensureNoPendingCard(ctx context.Context, tx *ent.Tx, q CardDraftSubmit) error {
	pending, err := tx.HcmPerReview.Query().Where(r.RevisionID(q.Draft.RevisionID), r.TenantID(q.Change.Tenant),
		r.BookID(q.Change.Book), r.Kind("CARD"), r.State("PENDING")).Exist(ctx)
	if err != nil || pending {
		if err == nil {
			err = roles.ErrConflict
		}
		return err
	}
	return nil
}

// writeCardRevision 冻结修订正文并更新当前经办绑定。
func writeCardRevision(ctx context.Context, tx *ent.Tx, q CardDraftSubmit) error {
	in, rev := q.Change, q.Draft.Revision
	// 正文只保存密文定位、摘要和范围，不复制卡号或原因。
	body, err := json.Marshal(map[string]any{"field": "CARD", "card": in.Card.UID, "reason": in.Reason.UID,
		"basis": in.Basis, "scope_basis": in.ScopeBasis, "profile": in.Profile, "works": in.Works, "name": in.Name,
		"subject": in.Subject, "submitter": in.Submitter, "photo": in.Photo, "edition": in.Edition})
	if err != nil {
		return err
	}
	// 修订仍为草稿，任何并发写回都会按版本冲突拒绝。
	return tx.HcmRevision.UpdateOneID(rev.ID).Where(rv.Version(rev.Version)).SetPayload(body).SetOwnerMemberID(int64(in.Member)).
		SetOwnerBindingID(in.Binding).AddVersion(1).Exec(ctx)
}

// publishCardDocket 更新换卡办理稿的依据、表单和经办。
func publishCardDocket(ctx context.Context, tx *ent.Tx, q CardDraftSubmit) (*ent.HcmPerDocket, error) {
	docket, in := q.Draft.Docket, q.Change
	next, err := tx.HcmPerDocket.UpdateOne(docket).Where(d.Version(docket.Version), d.RevisionID(docket.RevisionID)).SetBasisDigest(in.Basis).
		SetForm(q.Form).SetOwnerMember(int64(in.Member)).SetOwnerBindingID(in.Binding).AddVersion(1).Save(ctx)
	if err != nil {
		return nil, err
	}
	return next, nil
}

// recordCardDraftUse 新代待核与原单排他、参与人同事务落库。
func recordCardDraftUse(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, in CardRevision) error {
	// 同主体同公司只允许一笔在办换卡。
	if err := perstore.ReserveDocket(ctx, tx, doc); err != nil {
		return err
	}
	actor := flow.Actor{MemberID: in.Member, BindingID: in.Binding, PersonKey: in.ActorKey}
	return (perstore.DocketParticipant{Docket: doc, CommandID: in.Command, Role: "HANDLER", Actor: actor}).Add(ctx, tx)
}

// newCardDraftReview 生成下一代的唯一待核行。
func newCardDraftReview(ctx context.Context, tx *ent.Tx, revision int64, in CardRevision) (*ent.HcmPerReview, error) {
	gen, err := nextCardGeneration(ctx, tx, revision)
	if err != nil {
		return nil, err
	}
	return tx.HcmPerReview.Create().SetTenantID(in.Tenant).SetBookID(in.Book).SetRevisionID(revision).SetKind("CARD").
		SetObjectKey(fmt.Sprintf("card:%d", in.Person)).SetMemberID(int64(in.Member)).SetBindingID(in.Binding).SetActorKey(in.ActorKey).
		SetCommandID(in.Command).SetGeneration(gen).SetState("PENDING").SetBasisDigest(in.Basis).SetSetDigest(in.Basis).Save(ctx)
}

// nextCardGeneration 同一修订的旧代只留档，下一笔从最大代次继续递增。
func nextCardGeneration(ctx context.Context, tx *ent.Tx, revision int64) (int32, error) {
	rows, err := tx.HcmPerReview.Query().Where(r.RevisionID(revision), r.Kind("CARD")).All(ctx)
	if err != nil {
		return 0, err
	}
	// 旧代即使失效也占位，代次只能递增。
	var max int32
	for _, row := range rows {
		if row.Generation > max {
			max = row.Generation
		}
	}
	return max + 1, nil
}
