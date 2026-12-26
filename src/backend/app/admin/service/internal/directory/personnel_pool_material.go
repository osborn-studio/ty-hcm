// 审批原件使用当前平台用途和公司、单店资料版，不能用普通附件查看权代替。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// poolDocuments 本次事务的两级范围和入职必看材料。
type poolDocuments struct {
	fields    perstore.FieldVersion       // 公司和门店的有效资料版。
	originals *perstore.ApprovalOriginals // 本修订完整必看件及本人日志。
}

// poolMaterials 按本次工作台或具体办理批量核准资料，不能按单查询。
func (x *workSession) poolMaterials(all []*approvalTicket) error {
	q := perstore.ApprovalRange{Tenant: int64(x.Actor.TenantID), Book: x.Actor.BookID, User: int64(x.Actor.UserID)}
	var companies []string
	for _, t := range all {
		if t.pool == nil {
			continue
		}
		companies = append(companies, t.record.CompanyKey)
		if t.sourceKind() == "ENTRY" {
			q.Revisions = append(q.Revisions, t.row.ID)
		}
	}
	if len(companies) == 0 {
		return nil
	}
	versions, err := perstore.LoadFieldVersions(x.ctx, x.Tx.Client(), q.Tenant, companies)
	if err != nil {
		return err
	}
	for _, t := range all {
		if t.pool != nil {
			t.pool.fields, _ = versions.Resolve(t.record.CompanyKey, t.pool.docket.OrgID)
		}
	}
	return x.entryOriginals(q, all)
}

// entryOriginals 只读已选账套和本修订的受控资料。
func (x *workSession) entryOriginals(q perstore.ApprovalRange, all []*approvalTicket) error {
	if len(q.Revisions) == 0 {
		return nil
	}
	rows, err := perstore.LoadApprovalOriginals(x.ctx, x.Tx.Client(), q)
	if err != nil {
		return err
	}
	for _, t := range all {
		if t.pool != nil {
			t.pool.originals = rows[t.row.ID]
		}
	}
	return nil
}

// originalScope 送审只核资格和完整性，核看凭据在确定原池行后复验。
func (t *approvalTicket) originalScope(s *poolAssignment, n flow.Node, row scopeproof.Row) {
	p := t.pool
	if !p.originals.Available(p.docket) || n.Action != "approve" {
		return
	}
	a := s.Candidate.Assignee
	if !t.originalPermit(a, n, row) {
		return
	}
	// 代理不能使任一方突破自身可见范围。
	if s.Candidate.Delegation != nil {
		principal := s.Candidate.Principal
		grants := t.poolGrants(t.team.Members[principal.MemberID], n)
		if len(grants) == 0 || !t.originalPermit(principal, n, grants[0]) {
			return
		}
	}
	s.ViewSet = orgDigest(s.Basis, p.fields.Company, p.fields.Store, p.originals.Pieces)
}

// originalPermit 按完整审批动作同时验姓名、证件号、照片原件和工资。
func (t *approvalTicket) originalPermit(a flow.Actor, n flow.Node, row scopeproof.Row) bool {
	it := personnelItems(t.team.Catalog)[row.ItemID]
	profile, err := scopecatalog.NormalizeProfile(it.Profile)
	if err != nil {
		return false
	}
	q := t.approvalRequest(t.team.Members[a.MemberID], n.Action, n.Code, "APPROVING")
	q.Fields = map[string]string{"identity.photo": "original"}
	access := per.FieldAccess{Subject: t.pool.docket.SubjectKey}
	return access.AllowsVersion(q, []policy.Grant{approvalGrant(q, profile, row)}, t.pool.fields.Matrix)
}

// readProof 只有本人本次来源有权查看时才计算完整三阶段证据。
func (p *personnelTaskPool) readProof(s *poolAssignment, row *ent.HcmPerTaskPool) {
	if s.ViewSet == "" {
		return
	}
	r := perstore.ApprovalRead{Docket: p.docket, Task: p.task, Pool: row, UserID: s.userID, Company: p.fields.Company, Store: p.fields.Store}
	s.ViewSet, s.Viewed = r.Viewed(p.originals)
}
