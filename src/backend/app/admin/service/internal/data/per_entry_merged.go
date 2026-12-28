// 合并旧档只按已核准企业内归并链确认保留人，断链或环不得转为新主体。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/perstore"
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
	// 一次读取企业人员快照，后续只在内存中沿链核验。
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(int64(q.Tenant))).
		Select(p.FieldID, p.FieldPersonKey, p.FieldCanonicalID, p.FieldState).All(ctx)
	if err != nil {
		return false, err
	}
	return mergedSubjectSnapshot(q, rows)
}

// mergedSubjectSnapshot 复用统一别名规则，断链、环和非正常根均拒绝。
func mergedSubjectSnapshot(q subjectMerge, rows []*ent.HcmPerPerson) (bool, error) {
	aliases, err := perstore.AliasMap(rows)
	if err != nil || perstore.PolicyPerson(q.OldKey, aliases) != q.NewKey {
		return false, nil
	}
	// 最终保留人必须存在且为没有后继指向的 ACTIVE 档案。
	for _, row := range rows {
		if row.PersonKey == q.NewKey {
			return row.State == "ACTIVE" && row.CanonicalID == nil, nil
		}
	}
	return false, nil
}
