// 入职发起沿用未送修订。授权、受理命令、变更与事件均由调用方在同一企业锁内完成。
package perstore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
)

// DocketIssue 由发单服务在核验授权和本人后构造。登记主体与公司仅从库内读取。
type DocketIssue struct {
	Command             *ent.HcmCommand // 本事务已登记的发起命令。
	RegistrationID      int64           // 待发登记。
	RegistrationVersion int64           // 锁前看到的登记版本。
	RevisionID          int64           // 未送稿。
	ExpectedVersion     int64           // 草稿版本。
	Owner               flow.Actor      // 实际发起成员、绑定、本人。
	Store               int64           // 已获授权的门店稳定号。
}

// Open 发单时就跨账套阻止重复入职，不预先采用业务来源。任何一步失败调用方均须回滚。
func (q DocketIssue) Open(ctx context.Context, tx *ent.Tx) (*ent.HcmPerDocket, error) {
	k := q.Command
	if tx == nil || k == nil || k.ID <= 0 || k.TenantID <= 0 || k.BookID == nil || *k.BookID <= 0 ||
		k.ActionCode != "PER_ENTRY_ISSUE" || k.Outcome != "COMPLETED" || k.ResultRef != fmt.Sprint(q.RevisionID) || q.Store <= 0 {
		return nil, flow.ErrInvalid
	}
	reg, err := q.registration(ctx, tx)
	if err != nil {
		return nil, err
	}
	// 先校验原单与版本，禁止沿用已送审或他人的稿件。
	if err := q.draft(ctx, tx, reg); err != nil {
		return nil, err
	}
	d, err := q.create(ctx, tx, reg)
	if err != nil {
		return nil, docketError(err)
	}
	if err = CheckDocket(ctx, tx, d, "ISSUE"); err != nil {
		return nil, err
	}
	return q.reserve(ctx, tx, d)
}

// registration 已合并、撤销或发起人换绑的登记均不可复用。
func (q DocketIssue) registration(ctx context.Context, tx *ent.Tx) (*ent.HcmPerRegistration, error) {
	ok, err := tx.HcmPersonBinding.Query().Where(b.ID(q.Owner.BindingID), b.PersonKey(q.Owner.PersonKey), b.EndedAtIsNil()).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, flow.ErrForbidden
	}
	// 登记为发起依据，不代替当前办理授权。
	reg, err := tx.HcmPerRegistration.Query().Where(g.TenantID(q.Command.TenantID), g.ID(q.RegistrationID), g.Version(q.RegistrationVersion),
		g.IssueBookID(*q.Command.BookID), g.IssuerMember(int64(q.Owner.MemberID)), g.State("VERIFIED"), g.CaseIDNotNil(), g.CompanyKeyNotNil(), g.AliasIDIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		return nil, docketError(err)
	}
	if q.Command.ObjectKey != fmt.Sprintf("case:%d", *reg.CaseID) || reg.SubjectKey == "" || reg.SubjectKey != strings.TrimSpace(reg.SubjectKey) || reg.SubjectKey == q.Owner.PersonKey ||
		strings.TrimSpace(*reg.CompanyKey) == "" || len(reg.ScopeDigest) != 64 {
		return nil, flow.ErrInvalid
	}
	return reg, nil
}

// draft 以原单当前指针校验首版，不按未经核准的修订号倒查所有人。
func (q DocketIssue) draft(ctx context.Context, tx *ent.Tx, reg *ent.HcmPerRegistration) error {
	row, err := tx.HcmCase.Query().Where(c.ID(*reg.CaseID), c.TenantID(reg.TenantID), c.BookID(reg.IssueBookID), c.CompanyKey(*reg.CompanyKey),
		c.BusinessCode("PER"), c.CorrectionOfIDIsNil(), c.CurrentNo(1)).ForUpdate().Only(ctx)
	if err != nil {
		return docketError(err)
	}
	// 入职首稿以受理门店作作用对象，登记主体另存于办理记录。
	_, err = tx.HcmRevision.Query().Where(r.ID(q.RevisionID), r.Version(q.ExpectedVersion), r.TenantID(row.TenantID), r.BookID(row.BookID),
		r.CaseID(row.ID), r.RevisionNo(row.CurrentNo), r.PreviousIDIsNil(), r.OwnerMemberID(reg.IssuerMember), r.OwnerBindingID(q.Owner.BindingID),
		r.SubjectKey(fmt.Sprint(q.Store)), r.FormKey(draftFormKey), r.FormVersion(draftFormVersion), r.ApprovalState(draftState),
		r.SubmittedAtIsNil(), r.SubmitterBindingIDIsNil(), r.AcceptNoIsNil(), r.FlowRuleIDIsNil()).ForUpdate().OnlyID(ctx)
	return docketError(err)
}

// create 只保留登记引用和版本，不复制姓名、证件或表单原值。
func (q DocketIssue) create(ctx context.Context, tx *ent.Tx, reg *ent.HcmPerRegistration) (*ent.HcmPerDocket, error) {
	form, err := json.Marshal(map[string]int64{"registration": reg.ID, "version": reg.Version})
	if err != nil {
		return nil, err
	}
	subject, err := verifiedSubject(ctx, tx, reg)
	if err != nil {
		return nil, err
	}
	// 经办与员工的回避须按核实后的当前根判断。
	if subject.key == q.Owner.PersonKey {
		return nil, flow.ErrForbidden
	}
	if err = subject.checkEntry(ctx, tx, *reg.CaseID); err != nil {
		return nil, err
	}
	return tx.HcmPerDocket.Create().SetTenantID(reg.TenantID).SetBookID(reg.IssueBookID).SetCaseID(*reg.CaseID).
		SetRootCaseID(*reg.CaseID).SetRevisionID(q.RevisionID).SetKind("ENTRY").SetSubjectKey(subject.key).SetNillablePersonID(subject.id).
		SetCompanyKey(*reg.CompanyKey).SetOrgID(q.Store).SetOwnerMember(reg.IssuerMember).SetOwnerBindingID(q.Owner.BindingID).
		SetStage("FILL").SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(reg.ScopeDigest).SetForm(form).Save(ctx)
}

// reserve 不以登记号、原单号或请求号构造排他键。
func (q DocketIssue) reserve(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (*ent.HcmPerDocket, error) {
	if err := ReserveDocket(ctx, tx, d); err != nil {
		return nil, err
	}
	i := DocketParticipant{Docket: d, CommandID: q.Command.ID, Actor: q.Owner, Role: "HANDLER"}
	if err := i.Add(ctx, tx); err != nil {
		return nil, err
	}
	return d, nil
}
