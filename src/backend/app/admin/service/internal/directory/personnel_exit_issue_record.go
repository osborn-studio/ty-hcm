// 正式离职以当前工作和已签收的表单为来源，不伪造核准意见。
package directory

import (
	"encoding/json"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// issueWork 锁定实际工作，原工作只能由主核算账套在核实版本后发起。
func (t *approvalTicket) issueWork(in *api.PersonnelExitIssue) error {
	job, err := t.Tx.HcmPerEmployment.Query().Where(j.TenantID(int64(t.Actor.TenantID)), j.EmploymentNo(in.EmploymentNo)).ForUpdate().Only(t.ctx)
	if err != nil {
		return termLookupError(err)
	}
	if job.ExitRef != nil || job.OriginBookID != t.Actor.BookID || fmt.Sprint(job.Version) != in.ExpectedVersion {
		return ErrConflict
	}
	t.body.Term.Company = job.EmployerKey
	return t.issueItems(in)
}

// reviewIssuedExit 直接填写的申请按真实工作、主职和核算归属复验。恢复后的新修订按新工作版本比对。
func (t *approvalTicket) reviewIssuedExit(q perstore.Lookup) (*termChange, error) {
	p := t.body.Term
	if p == nil || p.Axis != "EXIT" || p.Day != q.Day.Format(time.DateOnly) || p.Last != q.Day.AddDate(0, 0, -1).Format(time.DateOnly) || p.Store != q.Store || p.Book != fmt.Sprint(q.Book) {
		return nil, ErrConflict
	}
	v := &termChange{approvalTicket: t, q: q, proof: *p}
	if err := v.reviewOriginal(); err != nil {
		return nil, err
	}
	if v.job.OriginBookID != q.Book || t.body.ExitItemsFrom == 0 && v.job.Version != q.Version {
		return nil, ErrConflict
	}
	// 新申请和替代都核真实锁期，不按旧接口的预置锁期政策放行。
	if err := v.checkExitLocks(q.Day.AddDate(0, 0, -1)); err != nil {
		return nil, err
	}
	v.digest = orgDigest(t.body.IssuedExit, v.job, v.segment, v.exitSegments, p)
	return v.reviewKind()
}

// recordExitIssue 正文密封后仅在办理登记保存引用，审计对象不含说明和交接正文。
func (v *termChange) recordExitIssue(req flow.Request, in *api.PersonnelExitIssue) (*api.PersonnelApprovalReceipt, error) {
	cmd, err := v.workSession.record(req, fmt.Sprint(v.record.ID), "COMPLETED")
	if err != nil {
		return nil, err
	}
	form, err := v.sealedExitForm(cmd, in)
	if err != nil {
		return nil, err
	}
	if err = v.registerExitIssue(cmd, form); err != nil {
		return nil, err
	}
	_, err = v.log(cmd, caseRef(v.record.ID), workLog{Revision: v.Value.Number, After: 1, Receipt: "DRAFT"})
	return v.receipt(), err
}

// sealedExitForm 将说明和交接正文一起密封，只引用本企业当前命令。
func (v *termChange) sealedExitForm(cmd *ent.HcmCommand, in *api.PersonnelExitIssue) ([]byte, error) {
	secret, err := json.Marshal(map[string]any{"explanation": in.Explanation, "handovers": in.Handovers})
	if err != nil {
		return nil, err
	}
	defer clear(secret)
	ref, err := perstore.RecordReason(v.ctx, v.Tx, cmd, string(secret))
	if err != nil {
		return nil, err
	}
	// 命令、密文及登记都是同一事务的新建行。
	return json.Marshal(map[string]string{"reasonId": fmt.Sprint(ref), "commandId": fmt.Sprint(cmd.ID)})
}

// registerExitIssue 本人和主店只取锁内原工作，登记同时记录本代经办。
func (v *termChange) registerExitIssue(cmd *ent.HcmCommand, form []byte) error {
	r := v.row
	person, err := v.Tx.HcmPerPerson.Query().Where(p.TenantID(r.TenantID), p.ID(v.job.PersonID)).Only(v.ctx)
	if err != nil {
		return err
	}
	if v.partyRoot(person.PersonKey) == v.partyRoot(v.me.Person) {
		return ErrForbidden
	}
	if err = v.ensureSingleExit(); err != nil {
		return err
	}
	// 从首修订起即保留雇佣和本人键，不依赖审批后补登记。
	doc, err := v.Tx.HcmPerDocket.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetCaseID(r.CaseID).SetRevisionID(r.ID).SetRootCaseID(r.CaseID).
		SetKind("EXIT").SetSubjectKey(person.PersonKey).SetPersonID(person.ID).SetEmploymentID(v.job.ID).SetCompanyKey(v.job.EmployerKey).SetOrgID(v.segment.OrgID).
		SetOwnerMember(r.OwnerMemberID).SetOwnerBindingID(r.OwnerBindingID).SetStage("SUBMIT").SetFillMode("NONE").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest(v.digest).SetForm(form).Save(v.ctx)
	if err != nil {
		return err
	}
	v.owners = &caseOwners{docket: doc}
	return v.recordHandler(cmd)
}

// ensureSingleExit 首次申请同时排除其他经办的待送草稿、已提交申请和待确认安排。
func (v *termChange) ensureSingleExit() error {
	job := v.job
	orig := &ent.HcmPerDocket{TenantID: job.TenantID, BookID: v.row.BookID, Kind: "EXIT", PersonID: &job.PersonID, EmploymentID: &job.ID, CompanyKey: job.EmployerKey, RevisionID: v.row.ID}
	cut, busy, err := perstore.LoadExitInterlock(v.ctx, v.Tx, orig, 0)
	if err != nil {
		return err
	}
	if cut != nil || busy != (per.ExitInterlock{}) {
		return ErrConflict
	}
	exists, err := v.Tx.HcmPerDocket.Query().Where(d.TenantID(job.TenantID), d.EmploymentID(job.ID), d.Kind("EXIT"), d.StageIn("SUBMIT", "DRAFT")).Exist(v.ctx)
	if err == nil && exists {
		return ErrConflict
	}
	return err
}
