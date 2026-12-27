// 组织变动按额度原键反查预占，不能通过提前停用名册绕过已经受理的预留。
package directory

import (
	"context"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmpercapacity"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
)

// scheduled 组织和部门均属于岗位依据。后续开放的岗位、容量不能随组织调整而失去来源。
func (x personnelImpact) scheduled(ctx context.Context, day time.Time) error {
	posts := x.tx.HcmPerPostVersion.Query().Where(p.TenantID(x.tenant), p.Or(p.OrgIDIn(x.units...), p.DepartmentIDIn(x.units...)))
	caps := x.tx.HcmPerCapacity.Query().Where(c.TenantID(x.tenant), c.OrgIDIn(x.units...))
	if x.position != "" {
		posts.Where(p.PositionKey(x.position))
		caps.Where(c.PositionKey(x.position))
	}
	// 首个失效日当天已经不占用，但仍需用其原额度键反查预留。
	if err := orgInUse(posts.Clone().Where(p.ReplacedByIsNil(), p.Or(p.ValidUntilIsNil(), p.ValidUntilGT(day))).Exist(ctx)); err != nil {
		return err
	}
	if err := orgInUse(caps.Clone().Where(c.SupersededByIsNil(), c.Or(c.ValidUntilIsNil(), c.ValidUntilGT(day))).Exist(ctx)); err != nil {
		return err
	}
	return x.reservations(ctx, day, posts, caps)
}

// reservations 汇总全部历史来源，按企业额度键匹配任何账套下的实际占用及未来预占。
func (x personnelImpact) reservations(ctx context.Context, day time.Time, posts *ent.HcmPerPostVersionQuery, caps *ent.HcmPerCapacityQuery) error {
	keys, err := posts.Unique(true).Select(p.FieldQuotaKey).Strings(ctx)
	if err != nil {
		return err
	}
	quota, err := caps.Unique(true).Select(c.FieldQuotaKey).Strings(ctx)
	if err != nil {
		return err
	}
	// 旧任职在新名册签发前也可能已经有待履行预占。
	segs := x.tx.HcmPerSegment.Query().Where(s.TenantID(x.tenant), s.OrgIDIn(x.units...))
	if x.position != "" {
		segs.Where(s.PositionKey(x.position))
	}
	used, err := segs.Unique(true).Select(s.FieldQuotaKey).Strings(ctx)
	if err != nil {
		return err
	}
	return x.reserved(ctx, day, append(append(keys, quota...), used...))
}

// reserved 纯预占已取消时可放行，已转实历史仍按真实生效片核对。
func (x personnelImpact) reserved(ctx context.Context, day time.Time, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	return orgInUse(x.tx.HcmPerSeat.Query().Where(perstore.SeatPeriod, u.TenantID(x.tenant), u.QuotaKeyIn(keys...), u.SupersededByIsNil(),
		u.Or(u.ValidUntilIsNil(), u.ValidUntilGT(day)), u.Or(u.StateIn("HELD", "USED"), u.SegmentIDNotNil())).Exist(ctx))
}
