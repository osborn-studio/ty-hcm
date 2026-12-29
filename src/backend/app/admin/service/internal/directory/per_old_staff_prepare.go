// 先以原登记冻结核对案。退补只换修订，不创建员工或占用编制。
package directory

import (
	"context"
	"encoding/json"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// oldStaffKey 原登记在企业内唯一，不能通过切账或换公司绕过待核。
func oldStaffKey(registration string) string { return orgDigest("OLD_STAFF", registration) }

// PrepareOldStaff 原号只出现在独立证明案，发单请求无原号字段。
func (a OldStaffAccess) PrepareOldStaff(ctx context.Context, q *api.OldStaffPreparation) (*api.OldStaffReply, error) {
	if q.Issue == nil {
		return nil, roles.ErrInvalid
	}
	q.Issue = a.numberEntry(q.Issue)
	if q.Issue.GetRehireEmploymentNo() != "" || !validDirectInput(q.Issue) || !validKey(q.RequestId) || q.Company != q.Issue.Terms.Company {
		return nil, roles.ErrInvalid
	}
	return oldStaffWork(ctx, a, func(s *oldStaffSession) (*api.OldStaffReply, error) {
		return s.prepareOriginal(q)
	})
}

// prepareOriginal 在同一次选账事务内复验登记号及原档。
func (s *oldStaffSession) prepareOriginal(q *api.OldStaffPreparation) (*api.OldStaffReply, error) {
	e := &entrySession{workSession: s.work, input: &api.PersonnelDraftRequest{ObjectId: q.Issue.Terms.Store}}
	plan, err := e.planDirect(s.SelfAccess, q.Issue)
	if err != nil {
		return nil, err
	}
	// 已有档案只能走正式返聘入口。
	g := plan.Issue.Registration
	if g.Case != 0 || g.Owner != nil {
		return nil, ErrOldStaffTaken
	}
	x, err := s.prepare(q, g)
	if err != nil {
		return nil, err
	}
	return x.create(q)
}

// prepare 身份来自与发单一致的登记解析，证明不能跨门店或跨企业挪用。
func (s *oldStaffSession) prepare(q *api.OldStaffPreparation, g data.EntryRegistration) (*oldStaffCase, error) {
	store, err := parseStore(q.Store)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	f := oldStaffForm{RevisionVersion: 1, Registration: g.Key, Subject: g.Subject, Name: g.Name, FormerName: q.FormerName, Company: q.Company, Store: q.Store,
		Target: q.Issue.Terms.Store, Start: q.Issue.Terms.Start, From: q.From, Until: q.Until, Number: q.Number, Maker: s.me.Person,
		Digest: q.Digest, Extension: q.Extension, Size: q.Size}
	doc := &ent.HcmPerDocket{TenantID: int64(g.Tenant), BookID: g.Book, OrgID: int64(store), OwnerMember: int64(s.me.MembershipID),
		OwnerBindingID: s.me.BindingID, SubjectKey: g.Subject, CompanyKey: q.Company, OwnerEpoch: 1}
	x := &oldStaffCase{oldStaffSession: s, doc: doc, form: f}
	if err = x.validate(q); err != nil {
		return nil, err
	}
	// 登记和发单内容分别绑定，防止更换登记对象或到岗条件。
	x.form.RegistrationDigest, err = x.registrationDigest()
	if err != nil {
		return nil, err
	}
	x.form.Intent, err = s.Materials.Keys.EntryIntent(doc.TenantID, []byte(issueDigest(q.Issue)))
	return x, err
}

// validate 原任职必须真实结束且与本次到岗无重叠。
func (x *oldStaffCase) validate(q *api.OldStaffPreparation) error {
	f := x.form
	if _, _, err := per.BusinessDates(f.period(), false); err != nil || f.Until > f.Start || f.Until > x.day {
		return roles.ErrInvalid
	}
	if n, err := per.BusinessKey(f.Number); err != nil || n != f.Number {
		return roles.ErrInvalid
	}
	if name, ok := per.ProfileText(f.FormerName, 120); !ok || name != f.FormerName {
		return roles.ErrInvalid
	}
	if note, ok := per.ProfileText(q.Note, 500); !ok || note != q.Note {
		return roles.ErrInvalid
	}
	return x.checkApplicant(q.Issue.Login)
}

// checkApplicant 已有账号不得按未建档新人登记，避免核对人以自己账号认领。
func (x *oldStaffCase) checkApplicant(login string) error {
	taken, err := x.tx.User.Query().Where(user.UsernameEQ(login), user.DeletedAtIsNil()).Exist(viewer.NewSystemViewerContext(x.ctx))
	if err != nil {
		return err
	}
	if taken {
		return ErrOldStaffTaken
	}
	if err := x.loadFields([]string{x.form.Company}); err != nil {
		return err
	}
	if !x.allowed(true) {
		return ErrOldStaffDenied
	}
	return x.noFile()
}

// noFile 只有无档主体可补认。存在工作或合并前档案时交回正式返聘核对。
func (x *oldStaffCase) noFile() error {
	f := x.form
	found, err := x.tx.HcmPerPerson.Query().Where(p.TenantID(x.doc.TenantID), p.PersonKey(f.Subject)).Exist(x.ctx)
	if err != nil {
		return err
	}
	if found || fieldPerson(f.Subject, x.aliases) != f.Subject || f.Until > f.Start || f.Until > x.day {
		return ErrOldStaffTaken
	}
	return nil
}

// root 首次建案与退补换版在企业锁内互斥。
func (x *oldStaffCase) root(previous string) (*ent.HcmCase, error) {
	key := oldStaffKey(x.form.Registration)
	row, err := x.tx.HcmCase.Query().Where(c.TenantID(x.doc.TenantID), c.BusinessCode("PER"), c.ObjectKey(key)).ForUpdate().Only(x.ctx)
	if ent.IsNotFound(err) && previous == "" {
		return x.tx.HcmCase.Create().SetTenantID(x.doc.TenantID).SetBookID(x.doc.BookID).SetBusinessCode("PER").SetObjectKey(key).SetCompanyKey(x.form.Company).SetCurrentNo(1).Save(x.ctx)
	}
	if err != nil || previous == "" || row.BookID != x.doc.BookID || row.CompanyKey != x.form.Company {
		return nil, ErrOldStaffChanged
	}
	// 退补只允许原人凭原登记重新提供材料。
	doc, err := x.query().Where(d.CaseID(row.ID), d.Stage("RETURNED"), d.OwnerBindingID(x.me.BindingID)).ForUpdate().Only(x.ctx)
	if err != nil || fmt.Sprint(doc.RevisionID) != previous {
		return nil, ErrOldStaffChanged
	}
	old, err := x.decodeOldStaff(doc)
	if err != nil || old.form.Intent != x.form.Intent || doc.SubjectKey != x.form.Subject {
		return nil, ErrOldStaffChanged
	}
	x.doc.ID, x.doc.OwnerEpoch, x.doc.ParentRevisionID = doc.ID, doc.OwnerEpoch+1, &doc.RevisionID
	return x.tx.HcmCase.UpdateOne(row).AddCurrentNo(1).AddVersion(1).Save(x.ctx)
}

// command 经办和复核各自记录真实会话的独立命令，不存请求正文。
func (x *oldStaffCase) command(action, key, digest string) (int64, error) {
	req := flow.Request{TenantID: x.User.TenantID, BookID: x.User.BookID, ActorKey: x.work.personnelActor(x.me.BindingID),
		ActionCode: action, ObjectKey: oldStaffKey(x.form.Registration), RequestKey: key, Digest: digest}
	cmd, err := x.work.record(req, fmt.Sprint(x.doc.CaseID), "COMPLETED")
	if ent.IsConstraintError(err) {
		return 0, ErrOldStaffChanged
	}
	if err != nil {
		return 0, err
	}
	_, err = x.work.log(cmd, req.ObjectKey, workLog{Before: x.doc.Version, After: x.doc.Version + 1})
	return cmd.ID, err
}

// create 核实说明独立密封，修订、办理稿、经办和命令原子建立。
func (x *oldStaffCase) create(q *api.OldStaffPreparation) (*api.OldStaffReply, error) {
	root, err := x.root(q.PreviousId)
	if err != nil {
		return nil, err
	}
	x.doc.CaseID, x.doc.RootCaseID = root.ID, root.ID
	digest, err := x.Materials.Keys.EntryDecisionDigest([]byte(orgDigest(x.form, q.Note)))
	if err != nil {
		return nil, err
	}
	x.form.Command, err = x.command("PER_STAFF_PREPARE", q.RequestId, digest)
	if err != nil {
		return nil, err
	}
	// 取得受理命令后才能密封说明，防止不同修订共用说明。
	if err = x.sealOriginal(q); err != nil {
		return nil, err
	}
	if err = x.revision(root); err != nil {
		return nil, err
	}
	return x.reply(), nil
}

// sealNote 修订只引用同案、同命令密封的核实说明。
func (x *oldStaffCase) sealNote(text string) error {
	note := []byte(text)
	defer clear(note)
	ref, err := x.Materials.Write(x.ctx, x.tx, data.SecretWrite{Use: x.use(data.OldStaffNote), Item: "REASON", Plain: note})
	if err != nil {
		return err
	}
	x.form.Note = ref.ID
	return nil
}

// use 证明与说明的使用范围不能互换。
func (x *oldStaffCase) use(scope string) data.SecretUse {
	return data.SecretUse{Tenant: x.doc.TenantID, Book: x.doc.BookID, Case: x.doc.CaseID, Company: x.form.Company, Subject: x.form.Subject, Command: x.form.Command, Scope: scope}
}

// revision 每次退补保留上一版，独立核对无需伪造入职审批或工作。
func (x *oldStaffCase) revision(root *ent.HcmCase) error {
	raw, err := json.Marshal(x.form)
	if err != nil {
		return err
	}
	doc := x.doc
	r, err := x.tx.HcmRevision.Create().SetTenantID(doc.TenantID).SetBookID(doc.BookID).SetCaseID(root.ID).SetRevisionNo(root.CurrentNo).
		SetNillablePreviousID(doc.ParentRevisionID).SetFormKey("old_staff").SetFormVersion("1").SetSubjectKey(doc.SubjectKey).
		SetOwnerMemberID(doc.OwnerMember).SetOwnerBindingID(doc.OwnerBindingID).SetPayload(raw).SetApprovalState("DRAFT").Save(x.ctx)
	if err != nil {
		return err
	}
	// 工作台和经办人记录同时指向新修订。
	doc.RevisionID = r.ID
	if err = x.docket(raw); err != nil {
		return err
	}
	actor := flow.Actor{MemberID: x.me.MembershipID, BindingID: x.me.BindingID, PersonKey: x.me.Person}
	return (perstore.DocketParticipant{Docket: x.doc, CommandID: x.form.Command, Actor: actor, Role: "HANDLER"}).Add(x.ctx, x.tx)
}

// docket 工作台只读取当前版，退补时同时撤销旧证明的核准资格。
func (x *oldStaffCase) docket(raw []byte) error {
	doc := x.doc
	var err error
	if doc.ID != 0 {
		x.doc, err = x.tx.HcmPerDocket.UpdateOneID(doc.ID).SetRevisionID(doc.RevisionID).SetNillableParentRevisionID(doc.ParentRevisionID).
			SetOrgID(doc.OrgID).SetOwnerEpoch(doc.OwnerEpoch).SetStage("DRAFT").SetBasisDigest(x.digest()).SetForm(raw).AddVersion(1).Save(x.ctx)
		return err
	}
	x.doc, err = x.tx.HcmPerDocket.Create().SetTenantID(doc.TenantID).SetBookID(doc.BookID).SetCaseID(doc.CaseID).SetRootCaseID(doc.CaseID).
		SetRevisionID(doc.RevisionID).SetKind("OLD_STAFF").SetSubjectKey(doc.SubjectKey).SetCompanyKey(doc.CompanyKey).SetOrgID(doc.OrgID).
		SetOwnerMember(doc.OwnerMember).SetOwnerBindingID(doc.OwnerBindingID).SetOwnerEpoch(1).SetMatchEpoch(1).SetStage("DRAFT").
		SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(x.digest()).SetForm(raw).Save(x.ctx)
	return err
}

// registrationDigest 未预发时也冻结空状态，防止另一登记在核对期间抢占原键。
func (x *oldStaffCase) registrationDigest() (string, error) {
	row, err := x.tx.HcmPerRegistration.Query().Where(reg.TenantID(x.doc.TenantID), reg.RegKey(x.form.Registration)).Only(x.ctx)
	if ent.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if row.IssueBookID != x.doc.BookID || row.SubjectKey != x.form.Subject || row.CaseID != nil || row.AliasID != nil {
		return "", ErrOldStaffChanged
	}
	return orgDigest(row.ID, row.Version, row.BodyDigest, row.ScopeDigest, row.VerifiedRef, row.State, row.CompanyKey), nil
}

// sameRegistration 只允许原申请和核准依据完整对应的本人沿用旧号。
func (x *oldStaffCase) sameRegistration() error {
	digest, err := x.registrationDigest()
	if err != nil {
		return err
	}
	if digest != x.form.RegistrationDigest {
		return ErrOldStaffChanged
	}
	return nil
}
