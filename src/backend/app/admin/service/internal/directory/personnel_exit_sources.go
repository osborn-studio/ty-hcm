// 只处理目标关系明确提供的授权来源，无法确认跨账资格时先阻断。
package directory

import (
	"entgo.io/ent/dialect/sql"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperaccesslink"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	gb "go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// grantOrigin 同名编号按原表分别计算。
type grantOrigin struct {
	Kind string // 分配、直授或委托
	ID   int64  // 原记录
}

// exitSources 每次送审和实际执行均在企业锁内重新加载。
type exitSources struct {
	*termChange
	links   []*ent.HcmPerAccessLink // 本雇佣在停权时刻仍有效的来源
	revoke  map[string][]int64      // 移除独立来源后仍需清退的授权
	shared  map[grantOrigin]bool    // 到期停权时保留原件，仍须使受影响会话失效
	members map[uint32]bool         // 需失效旧会话的成员
	ended   map[int64]bool          // 本次已经结束旧登录的账号
}

// loadSources 不根据员工号、姓名或账号猜测授权来源。
func (v *termChange) loadSources() error {
	return v.collectSources(false)
}

// collectSources 到期停权使用已经验收的完整依据核实其他工作，旧协议仍按原关系读取。
func (v *termChange) collectSources(cut bool) error {
	q := v.q
	links, err := v.Tx.HcmPerAccessLink.Query().Where(hcmperaccesslink.TenantID(q.Tenant), hcmperaccesslink.EmploymentID(v.job.ID),
		hcmperaccesslink.Or(hcmperaccesslink.EndedAtIsNil(), hcmperaccesslink.EndedAtGT(v.Now))).
		Order(ent.Asc(hcmperaccesslink.FieldID)).ForUpdate().All(v.ctx)
	if err != nil || len(links) == 0 {
		return err
	}
	x := &exitSources{termChange: v, links: links, revoke: map[string][]int64{}, members: map[uint32]bool{}}
	v.access = x
	// 涉及另一账套须先由其独立复核，不得跨账直接清退。
	ids := make([]int64, 0, len(links))
	for _, r := range links {
		if r.BookID != q.Book {
			return errManualCut
		}
		ids = append(ids, r.GrantRowID)
	}
	return x.filterOrigins(ids, cut)
}

// filterOrigins 只有同一原表、同一账套、同一授权行的其他生效雇佣才构成独立依据。
func (x *exitSources) filterOrigins(ids []int64, cut bool) error {
	q := x.q
	query := x.Tx.HcmPerAccessLink.Query().Where(hcmperaccesslink.TenantID(q.Tenant), hcmperaccesslink.BookID(q.Book),
		hcmperaccesslink.EmploymentIDNEQ(x.job.ID), hcmperaccesslink.Or(hcmperaccesslink.EndedAtIsNil(), hcmperaccesslink.EndedAtGT(x.Now)),
		hcmperaccesslink.GrantRowIDIn(ids...))
	if cut {
		return x.cutOrigins(query)
	}
	return x.legacyOrigins(query)
}

// legacyOrigins 旧协议原件尚未清点时只按原有雇佣期间判断。
func (x *exitSources) legacyOrigins(query *ent.HcmPerAccessLinkQuery) error {
	others, err := query.ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	active, err := x.independent(others)
	if err != nil {
		return err
	}
	// 不关闭尚有其他独立依据的授权本身。
	for _, r := range x.links {
		if !active[grantOrigin{r.Kind, r.GrantRowID}] {
			x.revoke[r.Kind] = append(x.revoke[r.Kind], r.GrantRowID)
		}
	}
	return x.checkAccess()
}

// independent 过期关系不提供资格，尚未获准生效的未来关系不能自动接管。
func (x *exitSources) independent(others []*ent.HcmPerAccessLink) (map[grantOrigin]bool, error) {
	active := map[grantOrigin]bool{}
	if len(others) == 0 {
		return active, nil
	}
	ids := make([]int64, 0, len(others))
	for _, r := range others {
		ids = append(ids, r.EmploymentID)
	}
	// 只认同企业已生效的关系。
	e := x.Tx.HcmPerEmployment.Query().Where(hcmperemployment.TenantID(x.q.Tenant), hcmperemployment.IDIn(ids...),
		hcmperemployment.ValidFromLTE(x.q.Day), hcmperemployment.Or(hcmperemployment.ValidUntilIsNil(), hcmperemployment.ValidUntilGT(x.q.Day)))
	jobs, err := e.ForShare().IDs(x.ctx)
	if err != nil {
		return nil, err
	}
	return independentRows(others, jobs), nil
}

// independentRows 以有效关系编号匹配独立的授权行。
func independentRows(others []*ent.HcmPerAccessLink, jobs []int64) map[grantOrigin]bool {
	active := map[grantOrigin]bool{}
	valid := map[int64]bool{}
	for _, id := range jobs {
		valid[id] = true
	}
	for _, r := range others {
		if valid[r.EmploymentID] {
			active[grantOrigin{r.Kind, r.GrantRowID}] = true
		}
	}
	return active
}

// cutOrigins 只保留当前仍有同原件有效工作依据的授权。全部受影响成员均须重新登录。
func (x *exitSources) cutOrigins(query *ent.HcmPerAccessLinkQuery) error {
	rows, err := query.Where(grantbasis.CurrentWorkLink(x.Now)).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	x.shared = make(map[grantOrigin]bool)
	for _, row := range rows {
		x.shared[grantOrigin{row.Kind, row.GrantRowID}] = true
	}
	// 只有本工作已经真实收口且其他工作仍支持原件时，才免于再次失效会话。
	done, err := x.closedSharedLinks()
	if err != nil {
		return err
	}
	for _, row := range x.links {
		if done[row.ID] {
			continue
		}
		x.revoke[row.Kind] = append(x.revoke[row.Kind], row.GrantRowID)
	}
	return x.checkAccess()
}

// closedSharedLinks 预约链接不可改写结束时刻，改期后以精确依据的历史版本和成功回执识别已停来源。
func (x *exitSources) closedSharedLinks() (map[int64]bool, error) {
	var ids []int64
	for _, row := range x.links {
		if row.EndedAt != nil && x.shared[grantOrigin{row.Kind, row.GrantRowID}] {
			ids = append(ids, row.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	// 缺失依据、仍有待收来源或缺少成功回执都不能跳过本次停权。
	rows, err := x.Tx.HcmPerGrantBasis.Query().Where(gb.TenantID(x.q.Tenant), gb.BookID(x.q.Book), gb.AccessLinkIDIn(ids...),
		gb.State("WORK"), gb.Kind("WORK"), gb.EndAtLTE(x.Now), x.priorCut).Select(gb.FieldAccessLinkID).All(x.ctx)
	done := make(map[int64]bool, len(rows))
	for _, row := range rows {
		done[*row.AccessLinkID] = true
	}
	return done, err
}

// priorCut 按执行时刻查验同一链接是否仍有未结束的依据。
func (x *exitSources) priorCut(s *sql.Selector) {
	s.Where(sql.P(func(b *sql.Builder) {
		b.WriteString(priorCutBasis).Arg(x.Now).WriteString("))")
	}))
}

// priorCutBasis 同账同工作对应的成功意图必须实际推进过该依据当前版本，不能仅凭时间推断。
const priorCutBasis = `EXISTS (
 SELECT FROM hcm_per_change c JOIN hcm_per_delivery d
 ON (d.tenant_id,d.book_id,d.command_id)=(c.tenant_id,c.book_id,c.command_id)
 JOIN hcm_per_access_link l ON (l.tenant_id,l.book_id,l.employment_id::text)=(d.tenant_id,d.book_id,d.target_ref)
 WHERE l.id=hcm_per_grant_basis.access_link_id AND l.proof_ref=hcm_per_grant_basis.proof_ref
 AND (c.object_id,c.object_version)=(hcm_per_grant_basis.id,hcm_per_grant_basis.version)
 AND c.object_kind='GRANT_BASIS' AND d.kind='EXIT_CUT' AND d.state='SUCCESS'
 AND d.receipt_key IS NOT NULL AND d.receipt_ref IS NOT NULL)
 AND NOT EXISTS (SELECT FROM hcm_per_grant_basis b
 WHERE b.access_link_id=hcm_per_grant_basis.access_link_id AND (b.end_at IS NULL OR b.end_at>`
