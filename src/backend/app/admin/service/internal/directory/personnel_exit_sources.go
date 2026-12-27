// 只处理目标关系明确提供的授权来源，无法确认跨账资格时先阻断。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperaccesslink"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/roles"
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
	members map[uint32]bool         // 需失效旧会话的成员
}

// loadSources 不根据员工号、姓名或账号猜测授权来源。
func (v *termChange) loadSources() error {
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
			return roles.ErrConflict
		}
		ids = append(ids, r.GrantRowID)
	}
	return x.filterOrigins(ids)
}

// filterOrigins 只有同一原表、同一账套、同一授权行的其他生效雇佣才构成独立依据。
func (x *exitSources) filterOrigins(ids []int64) error {
	q := x.q
	others, err := x.Tx.HcmPerAccessLink.Query().Where(hcmperaccesslink.TenantID(q.Tenant), hcmperaccesslink.BookID(q.Book),
		hcmperaccesslink.EmploymentIDNEQ(x.job.ID), hcmperaccesslink.Or(hcmperaccesslink.EndedAtIsNil(), hcmperaccesslink.EndedAtGT(x.Now)),
		hcmperaccesslink.GrantRowIDIn(ids...)).ForShare().All(x.ctx)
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
