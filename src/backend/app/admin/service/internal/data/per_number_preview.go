// 送审预览与受理共用号主判断和目标公司队列。这里只返回业务结论。
package data

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// PreviewNumber 绝不在预览时排队或提前取出将要发放的号码。
func (q NumberRequest) PreviewNumber(ctx context.Context, tx *ent.Tx) (string, error) {
	no, err := q.Lookup.Resolve()
	if err != nil {
		return "", err
	}
	if no != "" {
		if _, err = q.reuse(ctx, tx, no); err != nil {
			return "", err
		}
		return "沿用原工号", nil
	}
	return q.previewBalance(ctx, tx)
}

// previewBalance 首次入职只查余量，审批确认仍要在受理时核实。
func (q NumberRequest) previewBalance(ctx context.Context, tx *ent.Tx) (string, error) {
	s, err := q.lockSeries(ctx, tx)
	if err != nil {
		return "", err
	}
	if err = staffAvailability(s); err != nil {
		return numberFinding(s, err)
	}
	if _, err = q.lockedStaffRule(ctx, tx, s); err != nil {
		return "", err
	}
	return numberFinding(s, q.checkBalance(ctx, tx, s))
}

// numberFinding 在途预留排满不等同实发到上界。
func numberFinding(s *ent.HcmPerSeries, err error) (string, error) {
	switch {
	case err == nil:
		return "可申请新工号", nil
	case errors.Is(err, perstore.ErrSeriesSuspended):
		return "工号待核实", nil
	case errors.Is(err, perstore.ErrNumberOverflow) && s.VerifiedMax >= perstore.StaffLimit:
		return "五位工号已用尽", nil
	case errors.Is(err, perstore.ErrNumberWaiting) || errors.Is(err, perstore.ErrNumberOverflow):
		return "暂时没有余量", nil
	case errors.Is(err, orgfacts.ErrMissing):
		return "工号待核实", nil
	default:
		return "", err
	}
}
