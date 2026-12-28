// 合并旧档只按已核准企业内归并链确认保留人，断链或环不得转为新主体。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
)

// mergedSubject 核实旧主体沿 MERGED 链到达当前 ACTIVE 保留人，否则不承认归并。
func mergedSubject(ctx context.Context, tx *ent.Tx, tenant uint32, oldKey, newKey string) (bool, error) {
	if oldKey == "" || newKey == "" || oldKey == newKey {
		return false, nil
	}
	row, err := tx.HcmPerPerson.Query().Where(p.TenantID(int64(tenant)), p.PersonKey(oldKey)).Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// 单企业内逐层查保留人，限制层数并拒绝环或非正常目标。
	for steps := 0; steps < 32; steps++ {
		if row.PersonKey == newKey {
			return row.State == "ACTIVE" && row.CanonicalID == nil, nil
		}
		if row.State != "MERGED" || row.CanonicalID == nil {
			return false, nil
		}
		row, err = tx.HcmPerPerson.Query().Where(p.TenantID(int64(tenant)), p.ID(*row.CanonicalID)).Only(ctx)
		if ent.IsNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	return false, nil
}
