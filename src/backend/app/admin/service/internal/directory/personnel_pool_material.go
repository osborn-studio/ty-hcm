// 审批原件使用当前平台用途和公司、单店资料版，不能用普通附件查看权代替。
package directory

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// ApprovalViews 第 3 批的材料端提供原件集合与逐件核看结论，本卡不读取或签发核看日志。
type ApprovalViews interface {
	// CompleteOriginals 只返回当前企业、账套的一批修订是否齐备，不向工作台带出材料。
	CompleteOriginals(context.Context, *ent.Tx, ApprovalRevisions) (map[int64]bool, error)
	// RequireViewed 复用 0021 对本次锁定的实际人、来源、版本和整套材料的核实。
	RequireViewed(context.Context, *ent.Tx, per.ViewRoute) error
}

// ApprovalRevisions 一次事务内的受控入职修订集合。
type ApprovalRevisions struct {
	Tenant int64   // 选账企业。
	Book   int64   // 当前账套。
	IDs    []int64 // 本次涉及的入职修订。
}

// poolDocuments 本次事务的两级范围和入职必看材料。
type poolDocuments struct {
	fields   perstore.FieldVersion // 公司和门店的有效资料版。
	complete bool                  // 材料服务已核实本修订必看件齐备。
}

// poolMaterials 按本次工作台或具体办理批量核准资料，不能按单查询。
func (x *workSession) poolMaterials(all []*approvalTicket) error {
	q := ApprovalRevisions{Tenant: int64(x.Actor.TenantID), Book: x.Actor.BookID}
	var companies []string
	for _, t := range all {
		if t.pool == nil {
			continue
		}
		companies = append(companies, t.record.CompanyKey)
		if t.sourceKind() == "ENTRY" {
			q.IDs = append(q.IDs, t.row.ID)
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
func (x *workSession) entryOriginals(q ApprovalRevisions, all []*approvalTicket) error {
	if len(q.IDs) == 0 || x.approvalViews == nil {
		return nil
	}
	rows, err := x.approvalViews.CompleteOriginals(x.ctx, x.Tx, q)
	if err != nil {
		return err
	}
	for _, t := range all {
		if t.pool != nil {
			t.pool.complete = rows[t.row.ID]
		}
	}
	return nil
}

// originalScope 送审只核资格和完整性，核看凭据在确定原池行后复验。
func (t *approvalTicket) originalScope(s *poolAssignment, n flow.Node, row scopeproof.Row) {
	p := t.pool
	if !p.complete || n.Action != "approve" {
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
	s.ViewSet = orgDigest(s.Basis, p.fields.Company, p.fields.Store, p.docket.RevisionID)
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

// approvalViewed 只在本人入职同意时调用，使用已锁定来源。不在工作台或组池的循环中核看。
func (t *approvalTicket) approvalViewed() {
	p := t.pool
	if t.approvalViews == nil || p.task == nil || p.chosen == nil || p.chosen.ViewSet == "" || !p.complete {
		return
	}
	a, d, s := p.task, p.docket, p.chosen
	r := per.ViewRoute{Tenant: d.TenantID, Book: d.BookID, User: int64(t.Actor.UserID), Binding: t.me.BindingID,
		Case: d.CaseID, Revision: t.row.ID, OwnerEpoch: d.OwnerEpoch, Task: a.ID, Step: a.StepNo, Pool: s.ID, Generation: a.Generation, Purpose: "APPROVAL"}
	// 查询失败、未核看和其他来源一律不采信。
	if r.Valid() && t.approvalViews.RequireViewed(t.ctx, t.Tx, r) == nil {
		p.plan.ConfirmViewed(workActor(t.me), s.ViewSet)
	}
}
