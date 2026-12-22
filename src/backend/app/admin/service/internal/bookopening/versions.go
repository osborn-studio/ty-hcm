// 新开账套须同时满足审批起点以来的历史、当前与预约组织修订。
package bookopening

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"go-wind-admin/app/admin/service/internal/orgmapping"
)

// openingRange 以核准的映射起点为准，锁内只读一次组织版本。
func (req *application) openingRange(ctx context.Context, tx *ent.Tx, p *ent.HcmProvision) (orgmapping.Query, error) {
	rows, err := tx.HcmOrgVersion.Query().Where(hcmorgversion.TenantID(p.TenantID)).All(ctx)
	if err != nil {
		return orgmapping.Query{}, err
	}
	// 起点是批准原时刻，不提前换算为日期或截断为当天。
	query := orgmapping.Query{TenantID: req.a.TenantID, Root: uint32(p.RootOrgID), Zone: p.TimeZone, At: req.grant.From}
	for _, r := range rows {
		query.Rows = append(query.Rows, orgactivation.Node(r))
	}
	return query, req.checkRange(ctx, tx, p, len(rows) > 0)
}

// checkVersions 新映射保存后复核，任一时段缺少组织依据或核算冲突均回滚。
func checkVersions(ctx context.Context, tx *ent.Tx, query orgmapping.Query) error {
	if err := orgactivation.Check(ctx, tx.Client(), query.TenantID); err != nil {
		if err == orgactivation.ErrConflict {
			return ErrConflict
		}
		return err
	}
	// 未启用版本的旧企业仅沿用原目录约束。
	if len(query.Rows) == 0 {
		return nil
	}
	_, err := orgmapping.Verify(ctx, tx.Client(), query)
	if err == orgmapping.ErrConflict {
		return ErrConflict
	}
	return err
}
