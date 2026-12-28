// 合并旧档只按已核准企业内归并链确认保留人，断链或环不得转为新主体。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
)

// subjectMerge 保存一次企业内归并链核验的输入。
type subjectMerge struct {
	// Tenant 限定归并链所属企业。
	Tenant uint32
	// OldKey 是待确认的合并前主体键。
	OldKey string
	// NewKey 是期望到达的保留人主体键。
	NewKey string
}

// mergedSubject 核实旧主体沿 MERGED 链到达当前 ACTIVE 保留人，否则不承认归并。
func mergedSubject(ctx context.Context, tx *ent.Tx, q subjectMerge) (bool, error) {
	if q.OldKey == "" || q.NewKey == "" || q.OldKey == q.NewKey {
		return false, nil
	}
	// 从合并前主体开始，只读取同一企业的档案。
	row, err := tx.HcmPerPerson.Query().Where(p.TenantID(int64(q.Tenant)), p.PersonKey(q.OldKey)).Only(ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return followMergedSubject(ctx, tx, q, row)
}

// followMergedSubject 逐层核验保留人，限制层数并拒绝环或非正常目标。
func followMergedSubject(ctx context.Context, tx *ent.Tx, q subjectMerge, row *ent.HcmPerPerson) (bool, error) {
	var err error
	for steps := 0; steps < 32; steps++ {
		if row.PersonKey == q.NewKey {
			return row.State == "ACTIVE" && row.CanonicalID == nil, nil
		}
		if row.State != "MERGED" || row.CanonicalID == nil {
			return false, nil
		}
		// 下一层必须仍是同企业内已存在的保留人。
		row, err = tx.HcmPerPerson.Query().Where(p.TenantID(int64(q.Tenant)), p.ID(*row.CanonicalID)).Only(ctx)
		if ent.IsNotFound(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	return false, nil
}
