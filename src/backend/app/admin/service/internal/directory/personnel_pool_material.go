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
	// RequireViewed 缺少本次核看凭据返回 flow.ErrIncomplete，依赖故障另行上报。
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
	receiving per.FieldMatrix       // 跨店列表按接收店独立投影。
	fields    perstore.FieldVersion // 公司和门店的有效资料版。
	complete  bool                  // 材料服务已核实本修订必看件齐备。
}

// poolMaterials 按本次工作台或具体办理批量核准资料，不能按单查询。
func (x *workSession) poolMaterials(all []*approvalTicket) error {
	q, companies := x.poolRevisions(all)
	if len(companies) == 0 {
		return nil
	}
	versions, err := perstore.LoadFieldVersions(x.ctx, x.Tx.Client(), q.Tenant, companies)
	if err != nil {
		return err
	}
	// 同一批资料版分别解析原店和接收店，不继承另一门店的策略。
	for _, t := range all {
		if t.pool != nil {
			t.pool.fields, _ = versions.Resolve(t.record.CompanyKey, t.pool.docket.OrgID)
			if id := t.pool.docket.OtherOrgID; id != nil {
				other, _ := versions.Resolve(t.record.CompanyKey, *id)
				t.pool.receiving = other.Matrix
			}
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

// originalGrants 每行先通过完整的动作授权，再以同一行核对必看资料，不能跨行拼权。
func (t *approvalTicket) originalGrants(a flow.Actor, n flow.Node) []poolGrant {
	m := t.team.Members[a.MemberID]
	if m == nil || workActor(m) != a {
		return nil
	}
	var rows []poolGrant
	for _, row := range t.poolGrants(m, n) {
		original := t.pool.complete && n.Action == "approve" && t.originalPermit(a, n, row, "")
		rows = append(rows, poolGrant{row: row, original: original})
	}
	return rows
}

// originalPermit 按完整审批动作同时验姓名、证件号、照片原件和工资。
func (t *approvalTicket) originalPermit(a flow.Actor, n flow.Node, row scopeproof.Row, field string) bool {
	it := personnelItems(t.team.Catalog)[row.ItemID]
	profile, err := scopecatalog.NormalizeProfile(it.Profile)
	if err != nil {
		return false
	}
	q := t.approvalRequest(t.team.Members[a.MemberID], n.Action, n.Code, "APPROVING")
	q.Fields = map[string]string{"identity.photo": "original"}
	// 选读资料必须和必看项同属一份审批授权。
	if field != "" {
		q.Fields[field] = "read"
	}
	access := per.FieldAccess{Subject: t.pool.docket.SubjectKey}
	return access.AllowsVersion(q, []policy.Grant{approvalGrant(q, profile, row)}, t.pool.fields.Matrix)
}

// approvalViewed 同意时在锁内核看入职证件或更正证明，不在工作台组池中核看。
func (t *approvalTicket) approvalViewed(action string) error {
	p := t.pool
	if action == "APPROVE" && t.attachedProfile() {
		if t.approvalViews == nil || p.task == nil || p.chosen == nil {
			return flow.ErrIncomplete
		}
		return t.approvalViews.RequireViewed(t.ctx, t.Tx, t.originalRoute())
	}
	// 入职仍按规则指定的整套证件核看。
	if action != "APPROVE" || t.approvalViews == nil || t.sourceKind() != "ENTRY" {
		return nil
	}
	return t.entryViewed()
}

// entryViewed 只为入职规则指定的必看集合确认核看。
func (t *approvalTicket) entryViewed() error {
	p := t.pool
	if p.task == nil || p.chosen == nil || p.chosen.ViewSet == "" || !p.complete {
		return nil
	}
	r := t.originalRoute()
	// 凭据缺失与查询故障都阻止批准，只有前者需要用户补看。
	if !r.Valid() {
		return flow.ErrIncomplete
	}
	if err := t.approvalViews.RequireViewed(t.ctx, t.Tx, r); err != nil {
		return err
	}
	p.plan.ConfirmViewed(workActor(t.me), p.chosen.ViewSet)
	return nil
}

// poolRevisions 汇集候选所需公司，只有入职修订还需批查原件。
func (x *workSession) poolRevisions(all []*approvalTicket) (ApprovalRevisions, []string) {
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
	return q, companies
}
