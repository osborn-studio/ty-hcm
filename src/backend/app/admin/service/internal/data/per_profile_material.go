// 资料上传的来源单据、密文引用和归单写回集中在本文件，换卡与资料更正共用。
package data

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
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
	Employment   int64 // 换卡归单所属工作，供正式计期核对。
	Tenant       int64
	Book         int64
	Person       int64
	OwnerMember  int64
	OwnerBinding int64
	OwnerEpoch   int64
	Purpose      string
	Sequence     int32 // 同一换卡草稿沿用首张照片的槽位序号
	Edition      int64 // 该槽位本次上传版号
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

// materialDocKind 资料类别对应的原单、修订表单和阶段。
type materialDocKind struct {
	Kind    string
	FormKey string
	Stage   string
}

// materialKinds 换卡沿用 CARD 办理稿，资料更正使用独立 IDENTITY 草稿。
func materialKinds(purpose string) (materialDocKind, bool) {
	switch purpose {
	case "CARD":
		return materialDocKind{Kind: "CARD", FormKey: "card", Stage: "CARD"}, true
	case "NAME", "ID":
		return materialDocKind{Kind: "IDENTITY", FormKey: "profile", Stage: "DRAFT"}, true
	}
	return materialDocKind{}, false
}

// EnsureProfileMaterialDraft 复用同一经办与依据的草稿，存在在办换卡时返回原办理稿。
func EnsureProfileMaterialDraft(ctx context.Context, tx *ent.Tx, q MaterialDraftQuery) (*MaterialDraft, error) {
	kind, ok := materialKinds(q.Purpose)
	if tx == nil || !ok || !validMaterialQuery(q) {
		return nil, roles.ErrInvalid
	}
	// 先找可接续的草稿，找不到才建立来源原单和修订。
	doc, err := reuseMaterialDoc(ctx, tx, q, kind)
	if err != nil {
		return nil, err
	}
	if q.Purpose == "CARD" {
		if err = checkCardSlot(ctx, tx, doc, q); err != nil {
			return nil, err
		}
	}
	if doc != nil {
		return loadMaterialDraft(ctx, tx, doc, q.Purpose)
	}
	return createMaterialDraft(ctx, tx, q, kind)
}

// ErrCardSlot 首传时提示换照沿用原序号和下一版。
var ErrCardSlot = errors.New("换卡照片槽位或版号不符")

// checkCardSlot 仅限制同一换卡草稿，归单时仍按实际原件再次核对。
func checkCardSlot(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, q MaterialDraftQuery) error {
	var old per.Original
	if doc != nil {
		old = oldCardForm(doc).Card
	}
	if !cardEditionNext(old, q.Edition) {
		return ErrCardSlot
	}
	if old.ID == 0 {
		return nil
	}
	// 槽位序号以已归单原件记录为准。
	ok, err := tx.HcmPerAsset.Query().Where(a.ID(old.ID), a.TenantID(q.Tenant), a.Category("BANK_CARD"), a.SecretID(old.Secret),
		a.Edition(old.Edition), a.Seq(q.Sequence), a.SupersededAtIsNil()).Exist(ctx)
	if err == nil && !ok {
		return ErrCardSlot
	}
	return err
}

// validMaterialQuery 来源单据必须绑定真实经办、主体、公司和本次依据。
func validMaterialQuery(q MaterialDraftQuery) bool {
	if q.Tenant <= 0 || q.Book <= 0 || q.Person <= 0 || q.OwnerMember <= 0 || q.OwnerBinding <= 0 || q.At.IsZero() {
		return false
	}
	if q.Purpose == "CARD" && q.Employment <= 0 {
		return false
	}
	return q.Subject != "" && q.Company != "" && digestOK(q.Basis)
}

// reuseMaterialDoc 查找同一经办、本人、公司和依据下仍可接续的草稿。
func reuseMaterialDoc(ctx context.Context, tx *ent.Tx, q MaterialDraftQuery, kind materialDocKind) (*ent.HcmPerDocket, error) {
	rows, err := tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.PersonID(q.Person),
		d.SubjectKey(q.Subject), d.CompanyKey(q.Company), d.Kind(kind.Kind), d.Stage(kind.Stage), d.OwnerMember(q.OwnerMember),
		d.OwnerBindingID(q.OwnerBinding), d.BasisDigest(q.Basis)).Order(ent.Desc(d.FieldID)).Limit(10).All(ctx)
	if err != nil {
		return nil, err
	}
	// 姓名与证件各自使用独立草稿，不能仅按 KIND 合并。
	for _, doc := range rows {
		if materialDocMatches(doc, q.Purpose) {
			return doc, nil
		}
	}
	return nil, nil
}

// materialDocMatches 资料更正草稿还需要表单字段与本次用途一致。
func materialDocMatches(doc *ent.HcmPerDocket, purpose string) bool {
	if purpose == "CARD" {
		return true
	}
	var form profileMaterialForm
	return json.Unmarshal(doc.Form, &form) == nil && (form.Purpose == purpose || form.Field == purpose)
}

// materialDraftBuilder 复用事务和查询参数，分步建立来源原单、修订与办理稿。
type materialDraftBuilder struct {
	ctx     context.Context
	tx      *ent.Tx
	q       MaterialDraftQuery
	kind    materialDocKind
	caseRow *ent.HcmCase
	rev     *ent.HcmRevision
	doc     *ent.HcmPerDocket
}

// createMaterialDraft 建立新的资料上传来源单据和草稿修订。
func createMaterialDraft(ctx context.Context, tx *ent.Tx, q MaterialDraftQuery, kind materialDocKind) (*MaterialDraft, error) {
	b := &materialDraftBuilder{ctx: ctx, tx: tx, q: q, kind: kind}
	// 原单、修订和办理稿必须同事务建立。
	if err := b.install(); err != nil {
		return nil, err
	}
	return &MaterialDraft{CaseID: b.caseRow.ID, RevisionID: b.rev.ID, Docket: b.doc, Revision: b.rev, Purpose: q.Purpose}, nil
}

// install 依次写入来源原单、草稿修订和办理稿。
func (b *materialDraftBuilder) install() error {
	if err := b.installCase(); err != nil {
		return err
	}
	if err := b.installRevision(); err != nil {
		return err
	}
	return b.installDocket()
}

// installCase 来源原单只登记企业和主公司，不复制敏感资料。
func (b *materialDraftBuilder) installCase() error {
	row, err := b.tx.HcmCase.Create().SetTenantID(b.q.Tenant).SetBookID(b.q.Book).SetBusinessCode("PER").
		SetObjectKey(rand.Text()).SetCompanyKey(b.q.Company).SetCurrentNo(1).Save(b.ctx)
	if err != nil {
		return err
	}
	b.caseRow = row
	return nil
}

// installRevision 草稿修订在提交前只保存字段和依据。
func (b *materialDraftBuilder) installRevision() error {
	raw := []byte(`{}`)
	if b.q.Purpose != "CARD" {
		// 资料更正草稿记录用途与依据，便于按姓名或证件分别复用。
		form, err := json.Marshal(profileMaterialForm{Field: b.q.Purpose, Purpose: b.q.Purpose, Basis: b.q.Basis})
		if err != nil {
			return err
		}
		raw = form
	}
	rev, err := b.tx.HcmRevision.Create().SetTenantID(b.q.Tenant).SetBookID(b.q.Book).SetCaseID(b.caseRow.ID).SetRevisionNo(1).
		SetFormKey(b.kind.FormKey).SetFormVersion("1").SetSubjectKey(b.q.Subject).SetOwnerMemberID(b.q.OwnerMember).
		SetOwnerBindingID(b.q.OwnerBinding).SetPayload(raw).SetApprovalState("DRAFT").Save(b.ctx)
	if err != nil {
		return err
	}
	b.rev = rev
	return nil
}

// installDocket 办理稿冻结当前经办、主店与依据摘要，不预占排他。
func (b *materialDraftBuilder) installDocket() error {
	form, err := json.Marshal(map[string]any{"field": b.q.Purpose, "basis": b.q.Basis})
	if err != nil {
		return err
	}
	// 原单主体是本人，经办绑定只用于归单和后续识别。
	builder := b.tx.HcmPerDocket.Create().SetTenantID(b.q.Tenant).SetBookID(b.q.Book).SetCaseID(b.caseRow.ID).SetRootCaseID(b.caseRow.ID).
		SetRevisionID(b.rev.ID).SetKind(b.kind.Kind).SetSubjectKey(b.q.Subject).SetCompanyKey(b.q.Company).SetOrgID(b.q.Org).
		SetPersonID(b.q.Person).SetOwnerMember(b.q.OwnerMember).SetOwnerBindingID(b.q.OwnerBinding).SetOwnerEpoch(1).SetMatchEpoch(1).
		SetStage(b.kind.Stage).SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(b.q.Basis).SetForm(form)
	// 换卡办理与归单照片共用同一工作，其他证明仍按自身用途处理。
	if b.q.Purpose == "CARD" {
		builder.SetEmploymentID(b.q.Employment)
	}
	doc, err := builder.Save(b.ctx)
	if err != nil {
		return err
	}
	b.doc = doc
	return nil
}

// loadMaterialDraft 校验草稿原单与修订一致且仍为当前版本。
func loadMaterialDraft(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, purpose string) (*MaterialDraft, error) {
	kind, ok := materialKinds(purpose)
	if tx == nil || doc == nil || !ok {
		return nil, roles.ErrInvalid
	}
	rev, err := tx.HcmRevision.Query().Where(rv.ID(doc.RevisionID), rv.TenantID(doc.TenantID), rv.BookID(doc.BookID),
		rv.CaseID(doc.CaseID), rv.FormKey(kind.FormKey), rv.SubjectKey(doc.SubjectKey)).Only(ctx)
	if err != nil {
		return nil, err
	}
	return &MaterialDraft{CaseID: doc.CaseID, RevisionID: rev.ID, Docket: doc, Revision: rev, Purpose: purpose}, nil
}

// MaterialDraftLoad 按上传命令读取来源单据的查询条件。
type MaterialDraftLoad struct {
	Tenant, Book int64
	Command      *ent.HcmCommand
	Purpose      string
}

// LoadProfileMaterialDraft 按上传命令读取已受理的来源单据与修订。
func LoadProfileMaterialDraft(ctx context.Context, tx *ent.Tx, q MaterialDraftLoad) (*MaterialDraft, error) {
	if tx == nil || q.Command == nil || q.Tenant <= 0 || q.Book <= 0 || q.Purpose == "" ||
		q.Command.TenantID != q.Tenant || q.Command.BookID == nil || *q.Command.BookID != q.Book {
		return nil, roles.ErrInvalid
	}
	ref, err := ParseMaterialResultRef(q.Command.ResultRef)
	if err != nil || ref.CaseID <= 0 || ref.RevisionID <= 0 {
		return nil, roles.ErrInvalid
	}
	// 办理稿必须与命令登记的原单和修订完全一致。
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.CaseID(ref.CaseID), d.RevisionID(ref.RevisionID)).Only(ctx)
	if err != nil {
		return nil, err
	}
	return loadMaterialDraft(ctx, tx, doc, q.Purpose)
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
	// 已归单引用携带原件号与版次，未归单只记来源单据。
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

// profileMaterialForm 资料更正草稿只记录字段、依据和已归单材料定位。
type profileMaterialForm struct {
	Field     string                `json:"field"`
	Purpose   string                `json:"purpose,omitempty"`
	Basis     string                `json:"basis,omitempty"`
	Materials []profileMaterialSlot `json:"materials,omitempty"`
}

// profileMaterialSlot 同一资料页按槽位与序号保存最新原件定位。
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

// MaterialBind 一次归单需要写回的草稿、计划、用途与原位。
type MaterialBind struct {
	Draft MaterialDraft
	Plan  UploadPlan
	Use   SecretUse
	Asset UploadedAsset
	At    time.Time
}

// BindProfileMaterial 锁内归单：撤用旧版、写回草稿并记录命令结果引用。
func BindProfileMaterial(ctx context.Context, tx *ent.Tx, b MaterialBind) error {
	if tx == nil || b.Draft.Docket == nil || b.Draft.Revision == nil || b.Asset.ID <= 0 || b.Plan.Command <= 0 || b.At.IsZero() {
		return roles.ErrInvalid
	}
	original := per.Original{ID: b.Asset.ID, Edition: b.Asset.Edition, Secret: b.Asset.Ref.ID, UID: b.Asset.Ref.UID,
		Category: b.Asset.Category, Scope: b.Use.Scope}
	// 换卡与资料更正分别写回自己的来源单据。
	if b.Draft.Purpose == "CARD" {
		return bindCardMaterial(ctx, tx, b, original)
	}
	return bindIdentityMaterial(ctx, tx, b, original)
}

// bindCardMaterial 换卡草稿只允许向后换一版照片，换照使在办核对立即作废。
func bindCardMaterial(ctx context.Context, tx *ent.Tx, b MaterialBind, original per.Original) error {
	doc, draft := b.Draft.Docket, b.Draft
	old := oldCardForm(doc)
	if !cardEditionNext(old.Card, b.Plan.Edition) {
		return roles.ErrConflict
	}
	// 先撤用旧照片并收回在办核对，再更新当前办理稿。
	if err := supersedeSlot(ctx, tx, materialSlot{Plan: b.Plan, Old: old.Card, At: b.At}); err != nil {
		return err
	}
	if err := invalidateStaleCardReview(ctx, tx, doc, b.At); err != nil {
		return err
	}
	if err := refreshCardRevision(ctx, tx, draft, original); err != nil {
		return err
	}
	// 当前办理稿只保留最新原照，旧修订保留提交时的照片版本。
	media := cardPhotoMedia{Bind: b, Old: old, Original: original}
	if err := writeCardPhotoForm(ctx, tx, media); err != nil {
		return err
	}
	return markMaterialAttached(ctx, tx, materialAttachRef{Command: b.Plan.Command, CaseID: draft.CaseID,
		RevisionID: draft.RevisionID, Original: original})
}

// oldCardForm 解析当前换卡办理稿的对比表单，坏表单按空处理。
func oldCardForm(doc *ent.HcmPerDocket) comparisonForm {
	var old comparisonForm
	if json.Unmarshal(doc.Form, &old) != nil {
		return comparisonForm{}
	}
	return old
}

// cardEditionNext 同一换卡槽位只接受上一版之后的新版。
func cardEditionNext(old per.Original, edition int64) bool {
	return edition == old.Edition+1
}

// refreshCardRevision 未提交前同步草稿修订里的照片位置，已提交时保留冻结版本。
func refreshCardRevision(ctx context.Context, tx *ent.Tx, draft MaterialDraft, original per.Original) error {
	reviewed, err := anyCardReview(ctx, tx, draft)
	if err != nil || reviewed {
		return err
	}
	// 合并既有草稿正文，只替换当前照片和依据定位。
	body := map[string]any{}
	if raw, err := json.Marshal(draft.Revision.Payload); err == nil {
		_ = json.Unmarshal(raw, &body)
	}
	body["field"], body["basis"], body["photo"], body["edition"] = "CARD", draft.Docket.BasisDigest, original.ID, original.Edition
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return tx.HcmRevision.UpdateOneID(draft.RevisionID).Where(rv.Version(draft.Revision.Version)).SetPayload(payload).AddVersion(1).Exec(ctx)
}

// anyCardReview 判断该换卡修订是否已有历史核对行。
func anyCardReview(ctx context.Context, tx *ent.Tx, draft MaterialDraft) (bool, error) {
	return tx.HcmPerReview.Query().Where(r.RevisionID(draft.RevisionID), r.TenantID(draft.Docket.TenantID),
		r.BookID(draft.Docket.BookID), r.Kind("CARD")).Exist(ctx)
}

// cardPhotoMedia 换卡办理稿写回当前原照所需的已锁参数。
type cardPhotoMedia struct {
	Bind     MaterialBind
	Old      comparisonForm
	Original per.Original
}

// writeCardPhotoForm 写回新原照并提升办理稿版本。
func writeCardPhotoForm(ctx context.Context, tx *ent.Tx, m cardPhotoMedia) error {
	doc := m.Bind.Draft.Docket
	form, err := json.Marshal(cardMaterialForm{comparisonForm: comparisonForm{Revision: m.Bind.Draft.RevisionID,
		Originals: m.Old.Originals, Card: m.Original, Fields: m.Old.Fields}, Field: "CARD", Basis: doc.BasisDigest})
	if err != nil {
		return err
	}
	return saveMaterialForm(ctx, tx, doc, form)
}

// saveMaterialForm 按当前办理稿版本写回表单，并更新调用方实例版本。
func saveMaterialForm(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, form []byte) error {
	next, err := tx.HcmPerDocket.UpdateOne(doc).Where(d.Version(doc.Version), d.RevisionID(doc.RevisionID)).
		SetForm(form).AddVersion(1).Save(ctx)
	if err == nil {
		doc.Version = next.Version
	}
	return err
}

// invalidateStaleCardReview 照片被替换后旧核对整代失效，来源池与排他同步关闭。
func invalidateStaleCardReview(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, at time.Time) error {
	// 同人换卡在办排他，异常多行不能选择性作废。
	row, err := tx.HcmPerReview.Query().Where(r.RevisionID(doc.RevisionID), r.TenantID(doc.TenantID), r.BookID(doc.BookID),
		r.Kind("CARD"), r.StateIn("PENDING", "BLOCKED")).Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return InvalidateCardReview(ctx, tx, row, at)
}

// InvalidateCardReview 换照和重派均须关闭旧来源、撤销证明并释放原修订占用。
func InvalidateCardReview(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, at time.Time) error {
	if row == nil || row.Kind != "CARD" || (row.State != "PENDING" && row.State != "BLOCKED") {
		return roles.ErrConflict
	}
	if err := retirePendingReview(ctx, tx, row, at); err != nil {
		return err
	}
	return ReleaseCardDocket(ctx, tx, row, at)
}

// retirePendingReview 关闭来源池并把本代待核标为失效。
func retirePendingReview(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, at time.Time) error {
	// 受阻代已在升代时收回全部旧来源，无开放行可再次关闭。
	if row.State == "PENDING" {
		if err := CloseCardPool(ctx, tx, row, at); err != nil {
			return err
		}
	}
	// 旧证明、照片状态和来源全部清空，旧代不能继续确认。
	n, err := tx.HcmPerReview.Update().Where(r.ID(row.ID), r.TenantID(row.TenantID), r.BookID(row.BookID), r.Kind("CARD"),
		r.State(row.State), r.Generation(row.Generation), r.Version(row.Version)).ClearProofID().ClearPhotoState().ClearSourceKey().
		SetState("INVALID").SetUpdatedAt(at).AddVersion(1).Save(ctx)
	if err == nil && n != 1 {
		return roles.ErrConflict
	}
	return err
}

// closeCardExclusion 仅释放本修订的唯一在办占用，版本冲突或缺失都不允许结单。
func closeCardExclusion(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, at time.Time) error {
	n, err := tx.HcmPerExclusion.Update().Where(ex.TenantID(doc.TenantID), ex.CaseID(doc.CaseID), ex.RevisionID(doc.RevisionID), ex.Kind("CARD"),
		ex.ClosedAtIsNil()).SetClosedAt(at).SetUpdatedAt(at).AddVersion(1).Save(ctx)
	if err == nil && n != 1 {
		return roles.ErrConflict
	}
	return err
}

// bindIdentityMaterial 资料更正草稿按类别与序号保存最新材料，旧版只标记被替代。
func bindIdentityMaterial(ctx context.Context, tx *ent.Tx, b MaterialBind, original per.Original) error {
	doc, draft := b.Draft.Docket, b.Draft
	form, previous, ok := identitySlotChange(identitySlotInput{Raw: doc.Form, Purpose: b.Draft.Purpose,
		Basis: doc.BasisDigest, Plan: b.Plan, Original: original})
	if !ok {
		return roles.ErrConflict
	}
	// 旧材料只在本槽位内撤用，不跨原单搬运。
	if err := supersedeSlot(ctx, tx, materialSlot{Plan: b.Plan, Old: previous, At: b.At}); err != nil {
		return err
	}
	raw, err := json.Marshal(form)
	if err != nil {
		return err
	}
	if err := saveMaterialForm(ctx, tx, doc, raw); err != nil {
		return err
	}
	return markMaterialAttached(ctx, tx, materialAttachRef{Command: b.Plan.Command, CaseID: draft.CaseID,
		RevisionID: draft.RevisionID, Original: original})
}

// identitySlotInput 资料更正经办稿槽位变更所需的已锁输入。
type identitySlotInput struct {
	Raw      []byte
	Purpose  string
	Basis    string
	Plan     UploadPlan
	Original per.Original
}

// identitySlotChange 计算同一槽位的新表单，并返回被替代的旧原件。
func identitySlotChange(in identitySlotInput) (profileMaterialForm, per.Original, bool) {
	form := identityFormOf(in.Raw, in.Purpose)
	form.Basis = in.Basis
	previous, ok := identitySlotUpdate(&form, in.Plan, in.Original)
	return form, previous, ok
}

// identityFormOf 读取来源草稿表单，损坏或缺失时按本用途重建。
func identityFormOf(raw []byte, purpose string) profileMaterialForm {
	var form profileMaterialForm
	if json.Unmarshal(raw, &form) != nil {
		return profileMaterialForm{Field: purpose, Purpose: purpose}
	}
	return form
}

// identitySlotUpdate 同类同序号只接受向后一版，首次登记必须为第一版。
func identitySlotUpdate(form *profileMaterialForm, p UploadPlan, original per.Original) (per.Original, bool) {
	for i := range form.Materials {
		if form.Materials[i].Category != p.Category || form.Materials[i].Sequence != p.Sequence {
			continue
		}
		previous := form.Materials[i].Original
		if p.Edition != previous.Edition+1 {
			return per.Original{}, false
		}
		// 槽位已存在时只替换为下一版原件。
		form.Materials[i].Original = original
		return previous, true
	}
	if p.Edition != 1 {
		return per.Original{}, false
	}
	// 新槽位登记第一版原件。
	form.Materials = append(form.Materials, profileMaterialSlot{Category: p.Category, Sequence: p.Sequence, Original: original})
	return per.Original{}, true
}

// materialSlot 需要撤用的旧原件上下文。
type materialSlot struct {
	Plan UploadPlan
	Old  per.Original
	At   time.Time
}

// supersedeSlot 只撤用本槽位上一版原件，不能跨原单搬运。
func supersedeSlot(ctx context.Context, tx *ent.Tx, m materialSlot) error {
	old, p := m.Old, m.Plan
	if old.ID == 0 {
		return nil
	}
	// 撤用必须仍指向本企业、同版本、同槽位的未替代原件。
	n, err := tx.HcmPerAsset.Update().Where(a.ID(old.ID), a.TenantID(p.Tenant), a.Edition(old.Edition), a.SecretID(old.Secret),
		a.Category(p.Category), a.Seq(p.Sequence), a.SupersededAtIsNil()).SetSupersededAt(m.At).AddVersion(1).Save(ctx)
	if err == nil && n != 1 {
		return roles.ErrConflict
	}
	return err
}

// materialAttachRef 命令回执里需要保存的来源定位。
type materialAttachRef struct {
	Command            int64
	CaseID, RevisionID int64
	Original           per.Original
}

// markMaterialAttached 在命令回执记录来源单据与已归单原件定位，供断网重试回读。
func markMaterialAttached(ctx context.Context, tx *ent.Tx, r materialAttachRef) error {
	ref := fmt.Sprintf("case:%d:rev:%d:asset:%d:%d", r.CaseID, r.RevisionID, r.Original.ID, r.Original.Edition)
	_, err := tx.HcmCommand.UpdateOneID(r.Command).SetResultRef(ref).Save(ctx)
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

// MaterialRefQuery 按原件号与版次定位已归单材料。
type MaterialRefQuery struct {
	Tenant  int64
	AssetID int64
	Edition int64
}

// materialRefLoader 分步读取原件、密文、用途和来源办理稿。
type materialRefLoader struct {
	ctx    context.Context
	db     *ent.Client
	q      MaterialRefQuery
	asset  *ent.HcmPerAsset
	secret *ent.HcmPerSecret
	ret    *ent.HcmPerRetention
	doc    *ent.HcmPerDocket
}

// MaterialRef 按原件号与版次复核密文、来源原单和用途，缺任何一项均拒绝。
func MaterialRef(ctx context.Context, db *ent.Client, q MaterialRefQuery) (ProfileMaterialRef, error) {
	if db == nil || q.Tenant <= 0 || q.AssetID <= 0 || q.Edition <= 0 {
		return ProfileMaterialRef{}, roles.ErrInvalid
	}
	l := &materialRefLoader{ctx: ctx, db: db, q: q}
	// 任何一步缺失都不能拼出部分材料定位。
	if err := l.load(); err != nil {
		return ProfileMaterialRef{}, err
	}
	return l.result(), nil
}

// load 依次读取未替代原件、归单密文、有效用途和来源原单。
func (l *materialRefLoader) load() error {
	if err := l.loadAsset(); err != nil {
		return err
	}
	if err := l.loadSecret(); err != nil {
		return err
	}
	if err := l.loadRetention(); err != nil {
		return err
	}
	return l.loadDocket()
}

// loadAsset 原件必须仍为当前版本且未替代。
func (l *materialRefLoader) loadAsset() error {
	row, err := l.db.HcmPerAsset.Query().Where(a.TenantID(l.q.Tenant), a.ID(l.q.AssetID), a.Edition(l.q.Edition),
		a.SupersededAtIsNil()).Only(l.ctx)
	if err != nil {
		return err
	}
	l.asset = row
	return nil
}

// loadSecret 密文仍是本企业开放的归单附件密文。
func (l *materialRefLoader) loadSecret() error {
	row, err := l.db.HcmPerSecret.Query().Where(s.TenantID(l.q.Tenant), s.ID(l.asset.SecretID), s.Item("ASSET"),
		s.CaseIDNotNil(), s.EraseState("OPEN")).Only(l.ctx)
	if err != nil {
		return err
	}
	l.secret = row
	return nil
}

// loadRetention 当前用途未封闭且仍绑定来源原单。
func (l *materialRefLoader) loadRetention() error {
	row, err := l.db.HcmPerRetention.Query().Where(u.TenantID(l.q.Tenant), u.SecretID(l.secret.ID),
		u.CaseID(*l.secret.CaseID), u.State("OPEN"), u.ClosedAtIsNil()).Only(l.ctx)
	if err != nil {
		return err
	}
	l.ret = row
	return nil
}

// loadDocket 来源原单必须存在且明确人员归属。
func (l *materialRefLoader) loadDocket() error {
	row, err := l.db.HcmPerDocket.Query().Where(d.TenantID(l.q.Tenant), d.CaseID(*l.secret.CaseID)).Only(l.ctx)
	if err != nil {
		return err
	}
	if row.PersonID == nil {
		return roles.ErrInvalid
	}
	l.doc = row
	return nil
}

// result 把已核行组装成脱敏定位，材料类别只取服务端表单。
func (l *materialRefLoader) result() ProfileMaterialRef {
	return ProfileMaterialRef{Tenant: l.q.Tenant, Book: l.doc.BookID, CaseID: l.doc.CaseID, RevisionID: l.doc.RevisionID,
		AssetID: l.asset.ID, Edition: l.asset.Edition, SecretID: l.secret.ID, SecretUID: l.secret.UID,
		Category: l.asset.Category, Purpose: materialPurpose(l.doc), Scope: l.ret.ScopeKey,
		Person: *l.doc.PersonID, Subject: l.doc.SubjectKey, Company: l.doc.CompanyKey}
}

// materialPurpose 取来源办理稿的用途，兼容旧换卡表单。
func materialPurpose(doc *ent.HcmPerDocket) string {
	if doc.Kind == "CARD" {
		return "CARD"
	}
	var f profileMaterialForm
	if json.Unmarshal(doc.Form, &f) == nil && f.Purpose != "" {
		return f.Purpose
	}
	if json.Unmarshal(doc.Form, &f) == nil && f.Field != "" {
		return f.Field
	}
	return "NAME"
}

// ProfileProofDraft 用本企业当前附件反查原稿，只接受同一经办与用途的未送审证明。
func ProfileProofDraft(ctx context.Context, tx *ent.Tx, q MaterialDraftQuery, asset int64) (*MaterialDraft, SecretRef, error) {
	l := materialRefLoader{ctx: ctx, db: tx.Client(), q: MaterialRefQuery{Tenant: q.Tenant, AssetID: asset, Edition: q.Edition}}
	if err := l.load(); err != nil {
		if ent.IsNotFound(err) {
			return nil, SecretRef{}, roles.ErrConflict
		}
		return nil, SecretRef{}, err
	}
	// 当前槽位、人员、经办和依据须完全一致，不能借用旧稿或另一类材料。
	doc, ref := l.doc, l.result()
	if doc.Kind != "IDENTITY" || doc.Stage != "DRAFT" || doc.OwnerMember != q.OwnerMember || doc.OwnerBindingID != q.OwnerBinding ||
		doc.BasisDigest != q.Basis || ref.Book != q.Book || ref.Person != q.Person || ref.Subject != q.Subject || ref.Company != q.Company ||
		ref.Purpose != q.Purpose || ref.Category != "PROOF" || !ref.inProofSlot(doc) {
		return nil, SecretRef{}, roles.ErrConflict
	}
	draft, err := loadMaterialDraft(ctx, tx, doc, q.Purpose)
	if err != nil {
		return nil, SecretRef{}, err
	}
	return draft, reference(l.secret), nil
}

// inProofSlot 只使用本次草稿表单中仍在用的证明文件。
func (r ProfileMaterialRef) inProofSlot(doc *ent.HcmPerDocket) bool {
	var form profileMaterialForm
	if json.Unmarshal(doc.Form, &form) != nil || form.Field != r.Purpose || form.Basis != doc.BasisDigest {
		return false
	}
	// 对照资产、密文和用途的完整定位。
	for _, slot := range form.Materials {
		f := slot.Original
		if slot.Category == "PROOF" && f.Category == "PROOF" && f.ID == r.AssetID && f.Edition == r.Edition && f.Secret == r.SecretID && f.UID == r.SecretUID && f.Scope == r.Scope {
			return true
		}
	}
	return false
}

// ProfileProofSet 只准审批查看冻结的更正证明，不得带出同稿其余原件。
func ProfileProofSet(doc *ent.HcmPerDocket, secret int64) (per.OriginalSet, error) {
	var form profileMaterialForm
	if doc == nil || doc.Kind != "IDENTITY" || json.Unmarshal(doc.Form, &form) != nil {
		return per.OriginalSet{}, errSecret
	}
	// 槽位由已核准的密文定位，不接受客户端指定材料类别。
	for _, slot := range form.Materials {
		if slot.Original.Secret == secret && slot.Category == "PROOF" && slot.Original.Category == "PROOF" {
			return per.OriginalSet{Document: "PROFILE_PROOF", Files: []per.Original{slot.Original}}, nil
		}
	}
	return per.OriginalSet{}, errSecret
}

// CompleteDocument 只认同一补件草稿的证件槽位，不能以证明附件代替身份证两面或其他证件资料页。
func (d *MaterialDraft) CompleteDocument(kind string) bool {
	if d == nil || d.Purpose != "ID" || d.Docket == nil {
		return false
	}
	var form profileMaterialForm
	if json.Unmarshal(d.Docket.Form, &form) != nil || form.Field != "ID" || form.Basis != d.Docket.BasisDigest {
		return false
	}
	return form.completeDocument(kind)
}

// completeDocument 复用审批原件对双面、合件与资料页的判定。
func (form profileMaterialForm) completeDocument(kind string) bool {
	set := per.OriginalSet{Document: kind, Other: kind != "CN_ID"}
	for _, slot := range form.Materials {
		if !per.IdentityCategory(slot.Category) {
			continue
		}
		if slot.Category != slot.Original.Category {
			return false
		}
		// ID_BOTH 是经办明确登记的双面合件。
		if slot.Category == "ID_BOTH" {
			set.Confirmed = true
		}
		set.Files = append(set.Files, slot.Original)
	}
	return set.Valid("APPROVAL")
}
