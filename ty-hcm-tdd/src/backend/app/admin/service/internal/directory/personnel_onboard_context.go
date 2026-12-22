// 入职时按企业完整历史与主核算映射检查工作地，不能按经办人可见目录截断。
package directory

import (
	"go-wind-admin/app/admin/service/internal/bookrule"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	// 核准岗位与组织。
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/per"
)

// activePosition 岗位必须属于已批当前门店，长期首职不能引用提前截止的岗位。
func (x *localEntry) activePosition() bool {
	db, at := x.Tx.Client(), x.current.DueAt
	tenant, id := x.Actor.TenantID, uint32(x.rows.OrgID)
	_, err := db.OrgUnit.Query().Where(orgunit.TenantID(tenant), orgunit.ID(id), orgunit.StatusEQ("ON"), orgunit.DeletedAtIsNil()).ForShare().Only(x.ctx)
	if err != nil {
		return false
	}
	// 起点和结束按真实时刻判断，岗位代码在本组织内必须唯一。
	p, err := db.Position.Query().Where(position.TenantID(tenant), position.OrgUnitID(id), position.Code(x.rows.Position),
		position.StatusEQ("ON"), position.DeletedAtIsNil(), position.Or(position.StartAtIsNil(), position.StartAtLTE(at)), position.EndAtIsNil()).ForShare().Only(x.ctx)
	return err == nil && p.ID > 0
}

// organization 当前原始来源及已批准预约节点都参与复核。
func (x *localEntry) organization() (per.OrgPlan, error) {
	var plan per.OrgPlan
	tenant := x.row.TenantID
	p, err := x.Tx.HcmProvision.Query().Where(hcmprovision.TenantID(tenant), hcmprovision.State("ACTIVE")).Only(x.ctx)
	if err != nil {
		return plan, err
	}
	rows, err := x.Tx.HcmOrgVersion.Query().Where(hcmorgversion.TenantID(tenant)).All(x.ctx)
	if err != nil {
		return plan, err
	}
	// 组织历史启用后不得按当前目录名称推断授权。
	plan = per.OrgPlan{Tenant: x.Actor.TenantID, Root: uint32(p.RootOrgID), Zone: p.TimeZone}
	for _, r := range rows {
		plan.Nodes = append(plan.Nodes, orgactivation.Node(r))
	}
	return x.verifyOrg(plan)
}

// verifyOrg 门店必须从实际到岗日开始持续有效。
func (x *localEntry) verifyOrg(plan per.OrgPlan) (per.OrgPlan, error) {
	if orgperiod.Validate(plan.Nodes, plan.Root) != nil {
		return plan, ErrConflict
	}
	v, err := orgperiod.At(plan.Nodes, plan.Root, x.proofRow.Arrival)
	node := v[uint32(x.rows.OrgID)]
	if err != nil || node.Kind != "STORE" || node.Status != "ON" {
		return plan, ErrConflict
	}
	return plan, nil
}

// bookLinks 批量读取当前企业启用的核算账套，跨账套重叠也须阻断。
func (x *localEntry) bookLinks() ([]per.BookLink, error) {
	tenant := x.row.TenantID
	books, err := x.Tx.HcmBook.Query().Where(hcmbook.TenantID(tenant), hcmbook.Status("ENABLED")).All(x.ctx)
	if err != nil {
		return nil, err
	}
	// 有效账套按自己的业务时区判定。
	zones := map[int64]string{}
	for _, b := range books {
		zones[b.ID] = b.TimeZone
	}
	// 仅人事主核算有办理权。
	rows, err := x.Tx.HcmBookOrg.Query().Where(hcmbookorg.TenantID(tenant), hcmbookorg.Business("HR"), hcmbookorg.Purpose("PRIMARY")).All(x.ctx)
	if err != nil {
		return nil, err
	}
	return enabledEntryBooks(rows, zones), nil
}

// enabledEntryBooks 排除已经停用的核算方。
func enabledEntryBooks(rows []*ent.HcmBookOrg, zones map[int64]string) []per.BookLink {
	var out []per.BookLink
	for _, r := range rows {
		if z, ok := zones[r.BookID]; ok {
			out = append(out, entryBook(r, z))
		}
	}
	return out
}

// entryBook 生效截止都是半开时刻，账套日边界由领域规则换算。
func entryBook(r *ent.HcmBookOrg, zone string) per.BookLink {
	m := bookrule.Mapping{TenantID: r.TenantID, BookID: r.BookID, Purpose: r.Purpose, Business: r.Business, From: r.ValidFrom}
	if r.ValidUntil != nil {
		m.Until = *r.ValidUntil
	}
	return per.BookLink{Org: uint32(r.OrgID), Children: r.IncludeChildren, Zone: zone, Revision: r.Version, Evidence: r.Evidence, Mapping: m}
}
