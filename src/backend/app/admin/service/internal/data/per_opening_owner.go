// 原号查重仅在企业锁内生成现档的等值引用，页面不读第三人的原文。
package data

import (
	"context"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// OpeningOwners 归并多人文件中的原号及其历史别名。
func (q OpeningFactQuery) OpeningOwners(ctx context.Context, tx *ent.Tx, keys []string) (map[string]perstore.OpeningProfile, error) {
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(q.Tenant), p.PersonKeyIn(keys...)).All(ctx)
	if err != nil {
		return nil, err
	}
	roots := map[int64][]string{}
	for _, v := range rows {
		id := v.ID
		if v.CanonicalID != nil {
			id = *v.CanonicalID
		}
		roots[id] = append(roots[id], v.PersonKey)
	}
	// 原号已关联现档时，按当前姓名和证件标记比对。
	profiles, err := tx.HcmPerProfile.Query().Where(f.TenantID(q.Tenant), f.PersonIDIn(slices.Collect(maps.Keys(roots))...), f.ActiveUntilIsNil(),
		f.ActiveFromLTE(q.At), f.FieldCodeIn("NAME", "ID")).All(ctx)
	if err != nil {
		return nil, err
	}
	return q.ownerRefs(ctx, tx, roots, profiles)
}

// ownerRefs 只用正式补缺流程的资料校验方法。
func (q OpeningFactQuery) ownerRefs(ctx context.Context, tx *ent.Tx, roots map[int64][]string, rows []*ent.HcmPerProfile) (map[string]perstore.OpeningProfile, error) {
	secrets, err := q.profileSecrets(ctx, tx, rows)
	if err != nil {
		return nil, err
	}
	groups := map[int64][]*ent.HcmPerProfile{}
	for _, r := range rows {
		groups[r.PersonID] = append(groups[r.PersonID], r)
	}
	// 密文与当前版不符时禁止自行推断资料缺失。
	out := map[string]perstore.OpeningProfile{}
	for id, aliases := range roots {
		v, e := q.profileRefs(groups[id], secrets)
		if e != nil {
			return nil, e
		}
		for _, key := range aliases {
			out[key] = v
		}
	}
	return out, nil
}
