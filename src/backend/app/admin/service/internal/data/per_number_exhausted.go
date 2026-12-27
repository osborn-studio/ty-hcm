// 终止复用送审和实发的实际公司、核准号段、计数器与本人主号检查。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// Exhausted 仅已核准到上限且没有本人主号的办理返回当前不可继续的原件。
func (q NumberRequest) Exhausted(ctx context.Context, tx *ent.Tx) (*ent.HcmPerSeries, error) {
	no, err := q.Lookup.Resolve()
	if err != nil || no != "" {
		return nil, err
	}
	s, err := q.lockSeries(ctx, tx)
	if err != nil || s.State != "EXHAUSTED" {
		return nil, err
	}
	if s.VerifiedMax != perstore.StaffLimit || s.CheckRevisionID <= 0 || s.CheckedAt.After(q.At) {
		return nil, perstore.ErrSeriesChanged
	}
	// 号段待核不可充作真实用尽，核准格式、双签及水位须与当前政策一致。
	if _, err = q.lockedStaffRule(ctx, tx, s); err != nil {
		return nil, err
	}
	return s, nil
}
