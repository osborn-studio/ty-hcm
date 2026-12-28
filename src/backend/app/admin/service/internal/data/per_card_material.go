// 换卡照片先归入换卡来源单据，提交在同一修订上补齐密封引用和识别依据。
package data

import (
	"context"
	"encoding/json"
	"errors"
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
	Subject              string // 本人当前主体键
	OwnerMember          int64
	OwnerBinding         int64
	Basis                string
	Photo                int64
	Edition              int64
}

// ErrCardReattach 正式换卡原件不得在其他办理稿或新授权下直接复用。
var ErrCardReattach = errors.New("换卡照片需要重新归单")

// FindCardDraft 沿原件的真实密文和原单取唯一来源，仅本人入职照片返回空草稿。
func FindCardDraft(ctx context.Context, tx *ent.Tx, q CardDraftQuery) (*MaterialDraft, per.Original, error) {
	if tx == nil || !validCardDraftQuery(q) {
		return nil, per.Original{}, roles.ErrInvalid
	}
	source, err := cardPhotoOrigin(ctx, tx, q)
	if err != nil {
		return nil, per.Original{}, err
	}
	// 入职原件的主体由已生效的本人用途证明，不能把未命中草稿当作入职。
	if source.doc.Kind == "ENTRY" {
		return nil, per.Original{}, source.requireUse(ctx, tx, q.Subject, "")
	}
	photo, err := source.match(q)
	if err != nil {
		return nil, per.Original{}, err
	}
	if err = source.requireUse(ctx, tx, q.Subject, photo.Scope); err != nil {
		return nil, per.Original{}, err
	}
	draft, err := loadMaterialDraft(ctx, tx, source.doc, "CARD")
	return draft, photo, cardOriginError(err)
}

// validCardDraftQuery 提交依据、本人、经办和原件版号缺一不可。
func validCardDraftQuery(q CardDraftQuery) bool {
	return q.Tenant > 0 && q.Book > 0 && q.Person > 0 && q.Subject != "" && q.OwnerMember > 0 && q.OwnerBinding > 0 &&
		digestOK(q.Basis) && q.Photo > 0 && q.Edition > 0
}

// cardOrigin 从真实密文定位原单，不能由页面选择引用的办理稿。
type cardOrigin struct {
	doc    *ent.HcmPerDocket // 原件归属单据
	secret *ent.HcmPerSecret // 当前版本的受控密文
}

// cardOriginError 只有明确缺失才要求重新归单，数据库错误交给上层。
func cardOriginError(err error) error {
	if ent.IsNotFound(err) {
		return ErrCardReattach
	}
	return err
}

// cardPhotoOrigin 未撤用的照片、密文和原单必须属于同一企业和账套。
func cardPhotoOrigin(ctx context.Context, tx *ent.Tx, q CardDraftQuery) (*cardOrigin, error) {
	asset, err := tx.HcmPerAsset.Query().Where(a.ID(q.Photo), a.TenantID(q.Tenant), a.Edition(q.Edition),
		a.Category("BANK_CARD"), a.SupersededAtIsNil()).Only(ctx)
	if err != nil {
		return nil, cardOriginError(err)
	}
	secret, err := tx.HcmPerSecret.Query().Where(sc.TenantID(q.Tenant), sc.ID(asset.SecretID), sc.CaseIDNotNil(),
		sc.Item("ASSET"), sc.CipherNotNil(), sc.PurgedAtIsNil(), sc.EraseState("OPEN")).Only(ctx)
	if err != nil {
		return nil, cardOriginError(err)
	}
	// 直接按原件来源查单，不遍历同人的其他办理稿。
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.CaseID(*secret.CaseID),
		d.KindIn("CARD", "ENTRY")).Only(ctx)
	if err != nil {
		return nil, cardOriginError(err)
	}
	return &cardOrigin{doc: doc, secret: secret}, nil
}

// owns 与当前办理稿登记的人员、经办绑定及授权依据逐项相符。
func (q CardDraftQuery) owns(doc *ent.HcmPerDocket) bool {
	return doc.Kind == "CARD" && doc.Stage == "CARD" && doc.SubjectKey == q.Subject && doc.PersonID != nil && *doc.PersonID == q.Person &&
		doc.OwnerMember == q.OwnerMember && doc.OwnerBindingID == q.OwnerBinding && doc.BasisDigest == q.Basis
}

// match 正式原件必须在本次经办、依据、修订和唯一照片槽位下。
func (o *cardOrigin) match(q CardDraftQuery) (per.Original, error) {
	doc := o.doc
	if !q.owns(doc) {
		return per.Original{}, ErrCardReattach
	}
	// 表单与密文各自保存的定位必须相同。
	photo := oldCardForm(doc)
	if photo.Revision != doc.RevisionID || photo.Card.ID != q.Photo || photo.Card.Edition != q.Edition || photo.Card.Category != "BANK_CARD" ||
		o.secret.PersonID == nil || *o.secret.PersonID != q.Person || photo.Card.Secret != o.secret.ID || photo.Card.UID != o.secret.UID || photo.Card.Scope == "" {
		return per.Original{}, ErrCardReattach
	}
	return photo.Card, nil
}

// requireUse 本人用途始终绑定原单和账套，换卡还须核对原件所在的槽位。
func (o *cardOrigin) requireUse(ctx context.Context, tx *ent.Tx, subject, scope string) error {
	doc := o.doc
	query := tx.HcmPerRetention.Query().Where(u.TenantID(doc.TenantID), u.BookID(doc.BookID), u.SecretID(o.secret.ID),
		u.CaseID(doc.CaseID), u.SubjectKey(subject), u.CompanyKey(doc.CompanyKey), u.State("OPEN"), u.ClosedAtIsNil())
	if scope != "" {
		query.Where(u.ScopeKey(scope))
	}
	ok, err := query.Exist(ctx)
	if err == nil && !ok {
		return ErrCardReattach
	}
	return err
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
