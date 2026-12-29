// 页面草稿仅提供原单定位，正式发起重新核验完整安排、登记和账号。
package directory

import (
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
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
	id, err := per.RecordID(t.RevisionId)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	m.row, err = w.Tx.HcmRevision.Query().Where(r.ID(id), r.TenantID(int64(w.Actor.TenantID)), r.BookID(w.Actor.BookID), r.FormKey("entry"),
		r.OwnerMemberID(int64(m.owner.MemberID)), r.OwnerBindingID(m.owner.BindingID), r.SubjectKey(m.store)).Only(w.ctx)
	if ent.IsNotFound(err) {
		return nil, roles.ErrForbidden
	}
	if err != nil {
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
	if t.SourceVersion != fmt.Sprint(row.CaseID) || doc.CompanyKey != in.Terms.Company || doc.SubjectKey != EntrySubject(doc.TenantID, t.SourceKey) {
		return nil, roles.ErrConflict
	}
	if doc.Stage == "DRAFT" {
		if _, err := m.active(t); err != nil || t.ExpectedVersion != fmt.Sprint(row.Version) {
			return nil, roles.ErrConflict
		}
	} else if doc.Stage == "CANCELLED" || row.ApprovalState == "VOID" {
		return nil, roles.ErrConflict
	}
	// 当前门店已核，岗位、人员、账号和代录继续走原逻辑。
	b, err := m.directBuild(in)
	if err != nil {
		return nil, err
	}
	if b.Issue.Registration.Case != 0 && b.Issue.Registration.Case != row.CaseID {
		return nil, roles.ErrConflict
	}
	b.Issue.Registration.Case = row.CaseID
	b.Issue.Revision, b.Issue.Expected, b.Issue.DocketVersion = row.ID, row.Version, doc.Version
	return m.directPlan(in, b)
}
