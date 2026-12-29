// 启用核对前整批取出本人及已合并别名的当前主岗范围。
package data

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	w "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// OpeningAreas 复用现职截止和启用核对的主岗择期。
func (q OpeningFactQuery) OpeningAreas(ctx context.Context, tx *ent.Tx, ids []int64) (map[int64][]per.ActionArea, error) {
	roots, err := q.pageRoots(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	jobs, err := tx.HcmPerEmployment.Query().Where(w.TenantID(q.Tenant), w.PersonIDIn(slices.Collect(maps.Keys(roots))...)).All(ctx)
	if err != nil {
		return nil, err
	}
	// 原工作决定账套和有效日期。
	work := ProfileWorkQuery{Tenant: q.Tenant, At: q.At}
	uses, err := work.loadCutoffs(ctx, tx, jobs)
	if err != nil {
		return nil, err
	}
	owners := map[int64]int64{}
	for _, j := range jobs {
		owners[j.ID] = roots[j.PersonID]
	}
	return q.pageAreas(ctx, tx, uses, owners)
}

// pageRoots 新发生合并的旧根不能按原来的归属查阅。
func (q OpeningFactQuery) pageRoots(ctx context.Context, tx *ent.Tx, ids []int64) (map[int64]int64, error) {
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(q.Tenant), p.Or(p.IDIn(ids...), p.CanonicalIDIn(ids...))).All(ctx)
	if err != nil {
		return nil, err
	}
	// 有效人员和已合并别名使用同一根。
	roots := map[int64]int64{}
	for _, v := range rows {
		if v.CanonicalID != nil && v.State == "MERGED" {
			roots[v.ID] = *v.CanonicalID
		} else if v.State == "ACTIVE" && v.CanonicalID == nil {
			roots[v.ID] = v.ID
		}
	}
	// 每个待核根都必须仍然有效。
	for _, id := range ids {
		if roots[id] != id {
			return nil, roles.ErrConflict
		}
	}
	return roots, nil
}

// pageAreas 只读取当前组织，不解封现职员工的工资。
func (q OpeningFactQuery) pageAreas(ctx context.Context, tx *ent.Tx, uses []ProfileUse, owners map[int64]int64) (map[int64][]per.ActionArea, error) {
	days, err := q.activeDays(ctx, tx, uses)
	if err != nil {
		return nil, err
	}
	segs, err := q.activeSegments(ctx, tx, days)
	if err != nil {
		return nil, err
	}
	areas := map[int64][]per.ActionArea{}
	// 缺任一主岗不允许用部分范围核对。
	for _, use := range uses {
		seg := segs[use.Work]
		if seg == nil || seg.OrgID < 1 {
			return nil, roles.ErrConflict
		}
		id := owners[use.Work]
		areas[id] = append(areas[id], per.ActionArea{Book: use.Book, Company: use.Company, Store: fmt.Sprint(seg.OrgID)})
	}
	return areas, nil
}
