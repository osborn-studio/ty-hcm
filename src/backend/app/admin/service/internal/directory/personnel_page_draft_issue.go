// 页面草稿仅提供原单定位，正式发起重新核验完整安排、登记和账号。
package directory

import (
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/roles"
)

// planPageIssue 账号锁前只读，锁后再做同一核验，真正切换由原发单仓储完成。
func (w *workSession) planPageIssue(s SelfAccess, in *api.PersonnelIssueRequest) (*EntryIssuePlan, error) {
	t := in.Draft
	if !validDirectTerms(in.Terms) || t.ObjectId != in.Terms.Store || t.SourceKey != in.Registration {
		return nil, roles.ErrInvalid
	}
	m, err := w.pageSession(s, t.ObjectId)
	if err != nil {
		return nil, err
	}
	// 预读不提前获取原单写锁。
	if err = m.pageOwner(t.RevisionId); err != nil {
		return nil, err
	}
	if err = m.loadPageDoc(); err != nil {
		return nil, err
	}
	return m.continueIssue(in)
}

// continueIssue 只允许原稿的提交，已发起只能按原受理重放。
func (m *pageDraft) continueIssue(in *api.PersonnelIssueRequest) (*EntryIssuePlan, error) {
	t, row, doc := in.Draft, m.row, m.doc
	if t.SourceVersion != fmt.Sprint(row.CaseID) || doc.CompanyKey != in.Terms.Company || doc.Stage == "DRAFT" && doc.SubjectKey != EntrySubject(doc.TenantID, t.SourceKey) {
		return nil, roles.ErrConflict
	}
	if doc.Stage == "DRAFT" {
		if ref, err := m.active(t); err != nil || ref.Rehire != in.RehireEmploymentNo || t.ExpectedVersion != fmt.Sprint(row.Version) {
			return nil, roles.ErrConflict
		}
	} else if doc.Stage == "CANCELLED" || row.ApprovalState == "VOID" {
		return nil, roles.ErrConflict
	}
	return m.resumeIssue(in)
}

// resumeIssue 以同一版本的原单和办理稿接续正式流程。
func (m *pageDraft) resumeIssue(in *api.PersonnelIssueRequest) (*EntryIssuePlan, error) {
	row, doc := m.row, m.doc
	// 当前门店已核，岗位、人员、账号和代录继续走原逻辑。
	b, err := m.directBuild(in)
	if err != nil {
		return nil, err
	}
	if b.Issue.Registration.Case != 0 && b.Issue.Registration.Case != row.CaseID {
		return nil, roles.ErrConflict
	}
	if in.RehireEmploymentNo != "" && doc.Stage == "DRAFT" {
		b.Issue.DraftSubject = EntrySubject(doc.TenantID, in.Registration)
	}
	b.Issue.Registration.Case = row.CaseID
	b.Issue.Revision, b.Issue.Expected, b.Issue.DocketVersion = row.ID, row.Version, doc.Version
	return m.directPlan(in, b)
}

// checkPageNumber 已分配给草稿的登记号只能带原定位提交，禁止另建或绕过作废。
func (e *entrySession) checkPageNumber(in *api.PersonnelIssueRequest) error {
	if in.Draft != nil || !decimalRegistration(in.Registration) {
		return nil
	}
	tenant := int64(e.Actor.TenantID)
	used, err := e.Tx.HcmPerDocket.Query().Where(d.TenantID(tenant), d.Kind("ENTRY"),
		d.SubjectKey(EntrySubject(tenant, in.Registration)), d.StageIn("DRAFT", "CANCELLED")).Exist(e.ctx)
	if err != nil {
		return err
	}
	if used {
		return roles.ErrConflict
	}
	return nil
}
