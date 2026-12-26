// 只查当前企业和公司的工号，不取员工身份资料，也不按是否在职或是否仍作主号过滤。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseries"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// freezeAfterClaim 补录导致上限失真就地冻结，重复认领不重复升代。
func freezeAfterClaim(ctx context.Context, tx *ent.Tx, owner *ent.HcmPerStaffOwner) error {
	s, err := tx.HcmPerSeries.Query().Where(hcmperseries.TenantID(owner.TenantID), hcmperseries.CompanyKey(owner.CompanyKey)).
		ForUpdate().Only(ctx)
	// 未核准建序列的公司在首次核号时统一审查。
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// 已经停收的公司无需在补录重放时再次升代。
	if s.State != "NORMAL" || perstore.StaffHistoryCovered(s.Prefix, s.VerifiedMax, []string{owner.StaffNo}) {
		return nil
	}
	_, err = freezeStaff(ctx, tx, s)
	return err
}

// storedHistoryCovered 在企业锁内分别读取首位号主和全部历史标识，不能只查拟发一号。
func storedHistoryCovered(ctx context.Context, tx *ent.Tx, r perstore.StaffSeriesReview) (bool, error) {
	owners, err := tx.HcmPerStaffOwner.Query().Where(hcmperstaffowner.TenantID(r.Rule.TenantID),
		hcmperstaffowner.CompanyKey(r.Company)).Select(hcmperstaffowner.FieldStaffNo).Strings(ctx)
	if err != nil || !perstore.StaffHistoryCovered(r.Rule.Prefix, r.VerifiedMax, owners) {
		return false, err
	}
	// 包含原册尚未补认号主以及已成为别号的旧标识。
	numbers, err := tx.HcmPerIdentifier.Query().Where(hcmperidentifier.TenantID(r.Rule.TenantID), hcmperidentifier.Kind("STAFF"),
		hcmperidentifier.Namespace(r.Company)).Select(hcmperidentifier.FieldValueKey).Strings(ctx)
	if err != nil {
		return false, err
	}
	return perstore.StaffHistoryCovered(r.Rule.Prefix, r.VerifiedMax, numbers), nil
}

// checkStoredHistory 不能依赖上层漏报的历史开收或解冻。
func checkStoredHistory(ctx context.Context, tx *ent.Tx, r perstore.StaffSeriesReview) error {
	covered, err := storedHistoryCovered(ctx, tx, r)
	if err != nil {
		return err
	}
	if !covered {
		return perstore.ErrSeriesChanged
	}
	return nil
}
