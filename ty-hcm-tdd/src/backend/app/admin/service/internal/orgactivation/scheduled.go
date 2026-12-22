// 对尚未生效的停用计划按组织和时刻复核，不能把其他组织的截止日套到本节点。
package orgactivation

import (
	"context"
	"math"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
)

// deadlines 共用同一停用时刻的组织合并一组谓词。
type deadlines map[time.Time][]uint32

// CheckLinks 受理岗位或成员关系后，使用原事务的客户端检查所有未完成的停用修订。
func CheckLinks(ctx context.Context, db *ent.Client, tenantID uint32) error {
	if ctx == nil || db == nil || tenantID == 0 {
		return ErrConflict
	}
	rows, err := db.HcmOrgVersion.Query().Where(hcmorgversion.TenantID(int64(tenantID)),
		hcmorgversion.Status("OFF"), hcmorgversion.AppliedAtIsNil()).
		Select(hcmorgversion.FieldOrgID, hcmorgversion.FieldEffectiveAt).All(ctx)
	if err != nil {
		return err
	}
	// 每一项只读取自己的企业、组织与审批时刻，完成的历史不再阻断。
	stops := deadlines{}
	for _, row := range rows {
		if row.OrgID < 1 || row.OrgID > math.MaxUint32 || row.EffectiveAt.IsZero() {
			return ErrConflict
		}
		stops[row.EffectiveAt] = append(stops[row.EffectiveAt], uint32(row.OrgID))
	}
	d := dependencies{ctx: ctx, db: db, tenant: tenantID}
	return d.check(stops)
}

// overlaps 使用各表自身的 Ent 谓词构造整批条件。刚好截止不算占用，尚未开始的引用也受保护。
func overlaps[P ~func(*sql.Selector)](stops deadlines, ids func(...uint32) P, open P, after func(time.Time) P) P {
	groups := make([]P, 0, len(stops))
	// 每组只匹配该时刻停用的组织，防止异步停用互相干扰。
	for at, group := range stops {
		var live P = sql.OrPredicates(open, after(at))
		groups = append(groups, sql.AndPredicates(ids(group...), live))
	}
	return sql.OrPredicates(groups...)
}
