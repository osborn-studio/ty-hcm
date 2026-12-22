// 兼职与借调共用受控接收资料，原额引用和独立单位不能互换。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// assignmentFields 校验额外字段的适用边界，禁止在旧表单夹带支援资料。
func (p TermProof) assignmentFields() bool {
	if (p.Axis == "RESOLUTION") != (p.Resolution != nil) || p.Resolution != nil && !p.Resolution.valid(p.Value) {
		return false
	}
	if p.Axis == "EXIT" {
		return p.exitFields()
	}
	// 其余表单不得夹带离职清单。
	if p.Items != nil {
		return false
	}
	if p.Axis != "SECONDMENT" && p.Axis != "PART_TIME" {
		return (p.Axis == "TRANSFER") == (p.Target != nil) && p.Last == "" && p.ParentSegment == "" && p.ParentOccupancy == "" && p.Share == "" && p.Amount == ""
	}
	return p.additionalFields()
}

// additionalFields 支援与独立兼职都必须核验接收条件和份额。
func (p TermProof) additionalFields() bool {
	if !p.validTransfer() || p.Company != p.Target.Company || !keys(p.Share) {
		return false
	}
	if _, err := per.Quantity(p.Amount); err != nil {
		return false
	}
	if _, err := per.BusinessPeriod(p.Day, p.Last); err != nil || p.Last == "" {
		return false
	}
	// 兼职不能引用原段来占用同一份额。
	if p.Axis == "PART_TIME" {
		return p.ParentSegment == "" && p.ParentOccupancy == ""
	}
	return keys(p.ParentSegment, p.ParentOccupancy) && p.ParentOccupancy != p.Target.Occupancy
}

// AdditionalSeat 支援份额来自核准的原段，兼职另查接收店批准的真实单位。
func (q Lookup) AdditionalSeat(ctx context.Context, db *ent.Client, p TermProof) (SeatProof, error) {
	if !p.assignmentFields() || p.Target == nil {
		return SeatProof{}, roles.ErrConflict
	}
	if p.Axis == "SECONDMENT" {
		reserve := false
		return SeatProof{Company: p.Company, Store: p.Target.Store, Share: p.Share, Amount: p.Amount, Segment: p.Target.Segment, Quota: p.Target.Quota, Reserve: &reserve}, nil
	}
	// 独立名额必须另有批准的份额依据。
	if p.Axis != "PART_TIME" {
		return SeatProof{}, roles.ErrConflict
	}
	s, err := q.TransferSeat(ctx, db, p)
	if err != nil {
		return SeatProof{}, err
	}
	if s.Share != p.Share || s.Amount != p.Amount {
		return SeatProof{}, roles.ErrConflict
	}
	return s, nil
}
