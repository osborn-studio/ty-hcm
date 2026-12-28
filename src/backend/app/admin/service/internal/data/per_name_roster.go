// 启用名单双方均无证件照片时，核对资料打开记录只绑定本次名单和本代任务。
package data

import (
	"context"
	"crypto/rand"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/roles"
)

// nameRosterView 用名单密文定位实际打开的资料，不虚构照片或传输回执。
type nameRosterView struct {
	Supplement     *nameSupplementRef `json:",omitempty"` // 仅本候选本代的经办补证
	Docket         nameFact           // 本次名单原单版本
	SheetVersion   int64              // 名单密文版本
	CandidateState string             // 旧档缺件凭据类型
	Sheet          int64              // 本次名单
	State          string             // 名单一方的缺件事实
	Proof          NamePhotoProof     // 候选一方的三项依据及实际号码核对结果
}

// rosterFrame 只有合法的无件名单可跳过原件逐件核看，资格和回避仍须核实。
func (p NamePacket) rosterFrame(ctx context.Context, tx *ent.Tx) (*viewFrame, error) {
	f, err := p.Repo.granted(ctx, tx, p.Route, per.OriginalSet{})
	if err != nil || f.grant.Group != p.Command.Check.Set || !f.live(ctx) {
		return nil, roles.ErrForbidden
	}
	details, err := p.rosterDetails(ctx, tx)
	if err != nil {
		return nil, err
	}
	f.guardCommit()
	return p.bindRoster(ctx, f, details)
}

// bindRoster 以本代实际核对人、授权、当前候选、号码比对、核准名册和工号经历共同绑定打开记录。
func (p NamePacket) bindRoster(ctx context.Context, f *viewFrame, details *nameRosterView) (*viewFrame, error) {
	var err error
	details.Supplement, err = p.supplementRef(ctx, f.Tx)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal([]any{f.grant, p.Command.Check.Candidate, details})
	if err != nil {
		return nil, err
	}
	f.roster, f.digest, f.scope = details, f.grant.Group, sumText(raw)
	return f, nil
}

// rosterDetails 只接受名单来源；来源读取失败、状态未知或旧档实际有件均不能进入。
func (p NamePacket) rosterDetails(ctx context.Context, tx *ent.Tx) (*nameRosterView, error) {
	k := p.Command
	doc, err := p.rosterSource(ctx, tx, "REVIEW")
	if err != nil {
		return nil, err
	}
	sheet, err := rosterSheet(ctx, tx, doc)
	if err != nil {
		return nil, err
	}
	// 名单本人与旧档均须在当前事务内独立核实。
	state, err := rosterSubjectPhoto(ctx, tx, doc)
	if err != nil || state == "" {
		return nil, roles.ErrConflict
	}
	proof, err := NamePhotoProofFor(ctx, tx, NamePhotoGroup{Set: k.Set, Query: p.Query, At: k.At}, k.Check.Candidate)
	if err != nil || proof.Available || !proof.MissingProof {
		return nil, roles.ErrConflict
	}
	return &nameRosterView{Docket: nameFact{doc.ID, doc.Version}, Sheet: sheet.ID, SheetVersion: sheet.Version,
		CandidateState: candidatePhotoState(k.Set, k.Check.Candidate), State: state, Proof: proof}, nil
}

// rosterSource 名单行在当前事务内由适配器重新读取，禁止从命令提供另一份查重条件。
func (p NamePacket) rosterSource(ctx context.Context, tx *ent.Tx, kind string) (*ent.HcmPerDocket, error) {
	r, k := p.Route, p.Command
	row, err := tx.HcmPerReview.Query().Where(review.ID(r.Review), review.TenantID(r.Tenant), review.BookID(r.Book), review.RevisionID(r.Revision)).Only(ctx)
	if err != nil {
		return nil, err
	}
	src, doc, err := NameSourceForReview(ctx, tx.Client(), row)
	if err != nil || !rosterKind(doc, kind) || doc.CaseID != r.Case || doc.MatchEpoch != k.Set.Epoch || doc.SubjectKey != k.Set.Subject || doc.BasisDigest != k.Set.Basis {
		return nil, roles.ErrConflict
	}
	// 当前名单的核准标记必须与本组查重所用的完整条件相同。
	actual, err := src.Query(ctx, tx, NameSourceInput{Review: row, Docket: doc, Store: p.Repo.Store, At: k.At, Command: k})
	if err != nil || actual != p.Query {
		return nil, roles.ErrConflict
	}
	return doc, nil
}

// rosterKind 本人交新证只适用于入职及姓名更正，无件名单保持其独立来源。
func rosterKind(doc *ent.HcmPerDocket, kind string) bool {
	return doc != nil && (doc.Kind == kind || kind == "ENTRY" && doc.Kind == "IDENTITY")
}

// rosterSheet 来源适配器已按本单重读名单行，打开记录必须落在同一份仍可读的密封名单。
func rosterSheet(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) (*ent.HcmPerSecret, error) {
	var form struct {
		Ref SecretRef // 原单冻结的名单引用
	}
	if json.Unmarshal(doc.Form, &form) != nil || form.Ref.Item != "TEMP" || form.Ref.Tenant != doc.TenantID {
		return nil, roles.ErrConflict
	}
	ref := form.Ref
	return tx.HcmPerSecret.Query().Where(secret.TenantID(doc.TenantID), secret.CaseID(doc.CaseID), secret.ID(ref.ID), secret.UID(ref.UID),
		secret.Item("TEMP"), secret.EraseState("OPEN"), secret.PurgedAtIsNil(), secret.CipherNotNil()).Select(secret.FieldID, secret.FieldVersion).Only(ctx)
}

// rosterSubjectPhoto 核实名单原单及本人既有档案，封闭或待清的件不能转成无件。
func rosterSubjectPhoto(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) (string, error) {
	ids, err := tx.HcmPerPerson.Query().Where(person.TenantID(doc.TenantID), person.PersonKey(doc.SubjectKey)).IDs(ctx)
	if err != nil {
		return "", err
	}
	if doc.PersonID != nil {
		ids = append(ids, *doc.PersonID)
	}
	rows, err := photoStates(ctx, tx.HcmPerSecret.Query().Where(secret.TenantID(doc.TenantID), secret.Item("ASSET"),
		secret.Or(secret.CaseID(doc.CaseID), secret.PersonIDIn(ids...))))
	if err != nil {
		return "", err
	}
	return subjectPhoto(ctx, tx, doc, rows)
}

// openRoster 只由获准打开详情触发，列待办、试交意见和取件都不能代写。
func (f *viewFrame) openRoster(ctx context.Context) error {
	r := f.grant.Route
	if !f.live(ctx) || perlog.Trace(ctx) == "" {
		return roles.ErrForbidden
	}
	b := f.HcmPerViewLog.Create().SetTenantID(r.Tenant).SetBookID(r.Book).SetUserID(r.User).SetBindingID(r.Binding).
		SetPurpose(r.Purpose).SetCaseID(r.Case).SetRevisionID(r.Revision).SetReviewID(r.Review).SetPoolID(r.Pool).SetGeneration(r.Generation).
		SetSecretID(f.roster.Sheet).SetFieldCode("NAME_ROSTER").SetScopeDigest(f.scope).SetSetDigest(f.digest).SetTraceKey(perlog.Trace(ctx))
	if r.OwnerEpoch > 0 {
		b.SetOwnerEpoch(r.OwnerEpoch)
	}
	return b.SetReadKey(rand.Text()).SetPhase("OPENED").Exec(ctx)
}

// rosterHistory 只认本代同一授权下已实际打开且依据未变的资料，证据不足不得下结论。
func (f *viewFrame) rosterHistory(ctx context.Context) ([]string, error) {
	r, p := f.grant.Route, f.roster.Proof
	if !p.Marker || !p.Register || !p.History || !p.MissingProof || !f.live(ctx) {
		return nil, roles.ErrConflict
	}
	opened, err := baseViews(f.Tx, r).Where(v.ReviewID(r.Review), v.PoolID(r.Pool), v.Generation(r.Generation),
		v.FieldCode("NAME_ROSTER"), v.SecretID(f.roster.Sheet), v.AssetIDIsNil(), v.Phase("OPENED"), v.ScopeDigest(f.scope), v.SetDigest(f.digest)).Exist(ctx)
	if err != nil || !opened {
		return nil, roles.ErrConflict
	}
	return []string{f.scope}, nil
}

// withNewID 入职或姓名更正本人新交件必须全齐。旧档缺图时，另以本次第一件新证定位名册打开记录。
func (p NamePacket) withNewID(ctx context.Context, tx *ent.Tx, set per.OriginalSet) (*viewFrame, error) {
	f, err := p.Repo.authorized(ctx, tx, p.Route, set)
	k := p.Command
	state := candidatePhotoState(k.Set, k.Check.Candidate)
	if err != nil || state == "AVAILABLE" {
		return f, err
	}
	doc, err := p.rosterSource(ctx, tx, "ENTRY")
	if err != nil || len(f.pieces) == 0 || f.grant.Group != k.Check.Set {
		return nil, roles.ErrConflict
	}
	// 本人展示凭据不能代替候选旧档的三项依据。
	proof, err := NamePhotoProofFor(ctx, tx, NamePhotoGroup{Set: k.Set, Query: p.Query, At: k.At}, k.Check.Candidate)
	if err != nil || !proof.MissingProof || proof.Available {
		return nil, roles.ErrConflict
	}
	ref := f.pieces[0].ref
	detail := &nameRosterView{Docket: nameFact{doc.ID, doc.Version}, Sheet: ref.ID, SheetVersion: ref.Version, State: "AVAILABLE", CandidateState: state, Proof: proof}
	return p.bindRoster(ctx, f, detail)
}
