// 受理端只收原单、旧版和请求号，按锁内查询结果选择复用或重新发单。
package service

import (
	"context"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// ReissueEntry 沿用选账、人事请求原文校验和日志保护，不恢复旧草稿写入口。
func (s *Platform) ReissueEntry(ctx context.Context, q *api.EntryReissueRequest) (*api.EntryReissueReply, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryReissueReply, error) {
		id, err := w.ReissueEntry(ctx, q, s.reissue)
		if err != nil {
			return nil, err
		}
		return &api.EntryReissueReply{NewCaseId: fmt.Sprint(id)}, nil
	})
}

// reissue 每轮事务重新装配受理方，不跨重试沿用旧资料或授权。
func (s *Platform) reissue(ctx context.Context, tx *ent.Tx, w *directory.ReissueWork) (int64, error) {
	row := w.Doc
	k := ReissueKey{Tenant: row.TenantID, Book: row.BookID, Case: row.CaseID, EndVersion: row.Version}
	p := &reissueRepo{work: w}
	if s.Materials != nil {
		p.materials.Store = s.Materials(k.Tenant)
	}
	return (ReissueService{Port: p}).Reopen(ctx, tx, k)
}

// reissueRepo 只活在同一次命令事务，旧单及权限已由审批域锁定。
type reissueRepo struct {
	termination int64                    // 当前修订完成终止的命令号
	visit       directory.EntryStopFacts // 原单已核报到和原出勤跟进
	work        *directory.ReissueWork   // 当前授权
	issue       data.EntryIssue          // 受理登记
	materials   data.ReissueMaterials    // 本轮合法资料
}

// LockReissue 先比对结束版，已关联时只核两单范围，不再重算过期旧照片或占号。
func (r *reissueRepo) LockReissue(ctx context.Context, tx *ent.Tx, k ReissueKey) (ReissueScope, error) {
	f := r.scope()
	if f.Key() != k || !f.Source.inScope(f.Grant) {
		return f, roles.ErrForbidden
	}
	if err := r.closed(ctx, tx, &f); err != nil {
		return f, err
	}
	// 已经受理的版本不再开启资料用途。
	linked, err := r.link(ctx, tx, k)
	if err != nil || linked != nil {
		f.Linked = linked
		return f, err
	}
	if r.work.Prior {
		return f, roles.ErrConflict
	}
	err = r.prepare(ctx, tx, &f)
	return f, err
}

// scope 只取原单及本次实际办理人，已终止的整单对外归入取消。
func (r *reissueRepo) scope() ReissueScope {
	w, row := r.work, r.work.Doc
	scope := ArrivalScope{Tenant: row.TenantID, Book: row.BookID, Company: row.CompanyKey, Store: row.OrgID}
	key := ArrivalKey{Scope: scope, Case: row.CaseID, Revision: row.RevisionID, Day: row.EffectiveOn.Format(time.DateOnly)}
	actor := ReviewActor{Member: int64(w.Actor.MemberID), Binding: w.Actor.BindingID, Epoch: w.Epoch, Actor: w.Actor.PersonKey, Handle: true, Authority: w.Request.Digest}
	v := ArrivalCase{Key: key, Version: row.Version, Subject: row.SubjectKey, Aliases: w.Aliases, Zone: w.Zone, Now: w.Now, Execution: "NONE", Change: "NONE"}
	v.Review.Stage = "CANCELLED"
	return ReissueScope{Source: v, Grant: ArrivalGrant{Scope: scope, Actor: actor, Role: "HR"}}
}

// link 不能用同号的其他登记、串店新单或孤立回执充当重开结果。
func (r *reissueRepo) link(ctx context.Context, tx *ent.Tx, k ReissueKey) (*ReissueReceipt, error) {
	old := r.work.Doc
	reg, err := tx.HcmPerRegistration.Query().Where(g.TenantID(k.Tenant), g.RegKey(r.work.Key)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if reg.CaseID == nil || reg.IssueBookID != k.Book || reg.CompanyKey == nil || *reg.CompanyKey != old.CompanyKey || reg.SubjectKey != old.SubjectKey || reg.AliasID != nil {
		return nil, roles.ErrConflict
	}
	return r.checkLink(ctx, tx, k, *reg.CaseID)
}

// checkLink 新单仍须位于相同公司、门店和本人范围。
func (r *reissueRepo) checkLink(ctx context.Context, tx *ent.Tx, k ReissueKey, id int64) (*ReissueReceipt, error) {
	old := r.work.Doc
	ok, err := tx.HcmCase.Query().Where(c.TenantID(k.Tenant), c.BookID(k.Book), c.ID(id), c.CorrectionOfID(k.Case), c.BusinessCode("PER"), c.CompanyKey(old.CompanyKey)).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, roles.ErrConflict
	}
	// 只返回当前办理人还能访问的新单号。
	ok, err = tx.HcmPerDocket.Query().Where(d.TenantID(k.Tenant), d.BookID(k.Book), d.CaseID(id), d.Kind("ENTRY"), d.OrgID(old.OrgID), d.CompanyKey(old.CompanyKey), d.SubjectKey(old.SubjectKey)).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, roles.ErrForbidden
	}
	return &ReissueReceipt{Key: k, NewCase: id}, nil
}

// prepare 只有初次重开需要核准原账号、工作冲突、发号条件和仍有效的资料。
func (r *reissueRepo) prepare(ctx context.Context, tx *ent.Tx, f *ReissueScope) error {
	if err := r.employment(ctx, tx, f); err != nil {
		return err
	}
	day := f.Source.Key.Day
	if !f.Source.noVisit() {
		day = f.Source.Fact.Actual
	}
	// 已有真实报到的单据须用实到日检查。
	v, err := r.work.NewIssue(day)
	if err != nil {
		return err
	}
	r.issue = v
	f.NumberReady = true
	if err = r.account(ctx, tx, f); err != nil {
		return err
	}
	return r.read(ctx, tx, f)
}

// read 同时应用当前发单授权和对旧资料用途的复核。
func (r *reissueRepo) read(ctx context.Context, tx *ent.Tx, f *ReissueScope) error {
	r.materials.Doc, r.materials.Matrix, r.materials.Shared = r.work.Doc, r.work.Fields.Matrix, f.Shared
	r.materials.At = r.work.Now
	if err := r.materials.Read(ctx, tx); err != nil {
		return err
	}
	// 直接采用原值不继承确认或核验，现值发生变化另请本人确认。
	f.Reconfirm = r.materials.Changed
	r.candidates(f)
	return nil
}

// accountRow 异常终止以执行封代为准，已取消的入口仍按原期限清退。激活前淘汰的旧代不能使用。
func (r *reissueRepo) accountRow(ctx context.Context, tx *ent.Tx, old *ent.HcmPerDocket) (*ent.HcmPerEntryAccess, error) {
	state := a.Or(a.State("CANCELLED"), a.And(a.State("INVALID"), a.ExpiresAtNotNil()))
	if old.Stage == "TERMINATED" {
		state = a.Or(state, a.And(a.BindingIDNotNil(), a.StateIn("READ_ONLY", "WRITABLE")))
	}
	row, err := tx.HcmPerEntryAccess.Query().Where(a.TenantID(old.TenantID), a.BookID(old.BookID), a.CaseID(old.CaseID), a.RegistrationID(r.work.Registration.ID), state).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, roles.ErrConflict
	}
	return row, err
}

// account 新登记使用原核实账号。禁登专号不能被重开直接激活。
func (r *reissueRepo) account(ctx context.Context, tx *ent.Tx, f *ReissueScope) error {
	e, err := r.accountRow(ctx, tx, r.work.Doc)
	if err != nil {
		return err
	}
	// 账号未启用时不能凭重开自行建立绑定。
	o := &data.EntryOwner{User: uint32(e.UserID), Member: uint32(e.MemberID), Epoch: e.Epoch}
	if e.BindingID != nil {
		// 到期清退会升代，须通过原绑定及平台停用来源重新核准；其他入口沿用已锁原代。
		if e.State == "INVALID" {
			epoch, err := tx.HcmAccountEpoch.Get(ctx, e.UserID)
			if err != nil {
				return err
			}
			o.Epoch = epoch.Version
		}
		o.Binding = *e.BindingID
	} else {
		r.issue.Registration.PendingSource = e.ID
	}
	r.issue.Registration.Owner = o
	f.WasShared = !e.Dedicated
	return nil
}

// candidates 每一项的用途和绝对截止均已在资料锁内复核并挂接提交前复查。
func (r *reissueRepo) candidates(f *ReissueScope) {
	m := r.materials
	for field, v := range m.Values {
		f.Copies = append(f.Copies, ReissueItem{Field: field, Ref: v.Ref, Version: v.Edition, Current: v.Source == "SHARED", Until: m.Until[field], Readable: true, Reusable: true})
	}
}

// CreateOnce 新单受理、独立副本、本人入口和唯一关联均由原事务提交。
func (r *reissueRepo) CreateOnce(ctx context.Context, tx *ent.Tx, p ReissuePlan) (ReissueReceipt, error) {
	v := r.issue
	v.Registration.AfterVerified = r.associate
	v.Writable = r.materials.Writable(p.ReadOnly)
	id, err := data.IssueEntry(ctx, tx, v, r.materials.Offer(v))
	if err != nil {
		return ReissueReceipt{}, err
	}
	// 新单保留来源号，登记键另绑定原单结束版。
	if err = tx.HcmCase.UpdateOneID(id).Where(c.CorrectionOfIDIsNil()).SetCorrectionOfID(p.Key.Case).Exec(ctx); err != nil {
		return ReissueReceipt{}, err
	}
	if err = r.save(ctx, tx, id, p); err != nil {
		return ReissueReceipt{}, err
	}
	return ReissueReceipt{Key: p.Key, NewCase: id}, r.work.Receipt(v.Registration.Command, id)
}

// save 从新单反查新修订，替换全部已复制引用，禁止沿用原核验和本人声明。
func (r *reissueRepo) save(ctx context.Context, tx *ent.Tx, id int64, p ReissuePlan) error {
	row, err := r.reopenedRow(ctx, tx, id, p)
	if err != nil {
		return err
	}
	if err = r.replaceForm(ctx, tx, row, p); err != nil {
		return err
	}
	// 以新稿实际引用的姓名、证件冻结本稿查重结果。
	if err = r.materials.Store.FreezeReopenedNames(ctx, tx, data.ReopenedNames{Revision: row.RevisionID, Command: r.materials.Command, Actor: r.work.Actor, At: r.work.Now}); err != nil {
		return err
	}
	row, err = tx.HcmPerDocket.Get(ctx, row.ID)
	if err != nil {
		return err
	}
	return r.recordLink(ctx, tx, row, p)
}

// reopenedRow 新单须仍是同主体、企业和组织的待填写稿，并通过发单校验。
func (r *reissueRepo) reopenedRow(ctx context.Context, tx *ent.Tx, id int64, p ReissuePlan) (*ent.HcmPerDocket, error) {
	row, err := tx.HcmPerDocket.Query().Where(d.CaseID(id), d.BookID(p.Key.Book), d.TenantID(p.Key.Tenant), d.Stage("FILL")).Only(ctx)
	if err != nil {
		return nil, err
	}
	if row.SubjectKey != r.work.Doc.SubjectKey || row.CompanyKey != r.work.Doc.CompanyKey || row.OrgID != r.work.Doc.OrgID {
		return nil, roles.ErrConflict
	}
	return row, perstore.CheckDocket(ctx, tx, row, "ISSUE")
}

// replaceForm 新用途密封完成后同时切换写入范围与办理步骤。
func (r *reissueRepo) replaceForm(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, p ReissuePlan) error {
	var content data.FormContent
	if json.Unmarshal(row.Form, &content) != nil || content.Offer <= 0 {
		return roles.ErrConflict
	}
	content.Revision, content.Fields = row.RevisionID, p.Content.Fields
	// 只向新稿写入本次独立副本。
	r.materials.Target, r.materials.Command = row, r.issue.Registration.Command
	if err := r.materials.Copy(ctx, tx, &content); err != nil {
		return err
	}
	raw, err := json.Marshal(content)
	if err != nil {
		return err
	}
	return tx.HcmPerDocket.UpdateOne(row).Where(d.Version(row.Version)).SetStage(p.Stage).SetForm(raw).AddVersion(1).Exec(ctx)
}

// associate 使用本次发单返回的核实号关联档案。原登记号或页面自带的号均不能用于关联。
func (r *reissueRepo) associate(ctx context.Context, tx *ent.Tx, x data.VerifiedEntry) error {
	old := r.work.Doc
	row, err := tx.HcmPerDocket.Query().Where(d.TenantID(old.TenantID), d.BookID(old.BookID), d.SubjectKey(old.SubjectKey),
		d.OrgID(old.OrgID), d.CompanyKey(old.CompanyKey), d.RevisionID(x.Revision), d.Stage("FILL")).Only(ctx)
	if err != nil {
		return err
	}
	if err = writeReissueLink(ctx, tx, row, x); err != nil {
		return err
	}
	return (perstore.DocketLink{Tenant: old.TenantID, Registration: x.ID, Version: x.Version, Revision: x.Revision}).Associate(ctx, tx)
}

// writeReissueLink 关联服务要求办理稿指向本次核实版，完成后由新稿覆盖这次交接引用。
func writeReissueLink(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, x data.VerifiedEntry) error {
	var form struct {
		data.EntryRefs       // 本次密封的安排
		Registration   int64 // 本次登记号
		Version        int64 // 新登记核准版
	}
	if json.Unmarshal(row.Form, &form) != nil || form.Offer <= 0 {
		return roles.ErrConflict
	}
	form.Registration, form.Version = x.ID, x.Version
	raw, err := json.Marshal(form)
	if err != nil {
		return err
	}
	return tx.HcmPerDocket.UpdateOne(row).Where(d.Version(row.Version)).SetForm(raw).AddVersion(1).Exec(ctx)
}
