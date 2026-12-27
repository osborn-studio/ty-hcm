// 接收门店、岗位、工资组和责任只取核准版本。
package perstore

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TransferTarget 仅允许接收所需的白名单字段。
type TransferTarget struct {
	EntryProof        // 批准的接收岗位、责任和日历，禁止借用入职回执
	Object     string `json:"object"`               // 目录中的接收对象
	Occupancy  string `json:"occupancy"`            // 独立名额依据
	StaffNo    string `json:"staffNo"`              // 跨雇主时的接收工号
	SeatExempt bool   `json:"seatExempt,omitempty"` // 明确核准的劳务免占
	ExemptRef  *int64 `json:"exemptRef,omitempty"`  // 受控原因，不接申请端明文
}

// UnmarshalJSON 对接收方单独执行严格字段核对，避免嵌套键绕过校验。
func (d *TransferTarget) UnmarshalJSON(raw []byte) error {
	type target TransferTarget
	return decode(raw, (*target)(d))
}

// TransferSeat 接收单位与岗位及用工主体必须在生效日完全一致。
func (q Lookup) TransferSeat(ctx context.Context, db *ent.Client, p TermProof) (SeatProof, error) {
	d := p.Target
	if !p.validTransfer() {
		return SeatProof{}, roles.ErrConflict
	}
	q.Store = d.Store
	// 按接收店查找唯一的名额批准行。
	seat, err := q.approvedSeat(ctx, db, d.Occupancy, d.SeatExempt)
	if err != nil {
		return SeatProof{}, err
	}
	if seat.Company != d.Company || seat.Quota != d.Quota || seat.Segment != d.Segment {
		return SeatProof{}, roles.ErrConflict
	}
	return seat, nil
}

// OtherSide 同店且同雇主的换岗、兼岗只核一侧。跨店或跨雇主必须独立核对接收侧。
func (p *TermProof) OtherSide() *TransferTarget {
	if p == nil || p.Target == nil || p.Target.Store == p.Store && p.Target.Company == p.Company {
		return nil
	}
	return p.Target
}

// validTransfer 同雇主不改变用工状态和工号，跨雇主须重新明确。
func (p TermProof) validTransfer() bool {
	d := p.Target
	if d == nil || p.Proof != "" || p.Value != "" || !keys(d.Store, d.Company, d.Object, d.Segment, d.Occupancy, d.Relation) {
		return false
	}
	// 换岗和兼岗可留在本店，临时支援必须另有接收店。
	if p.OtherSide() == nil && p.Axis != "TRANSFER" && p.Axis != "PART_TIME" {
		return false
	}
	// 同店换公司仍是调动，不能作为兼岗或临时支援受理。
	if d.Store == p.Store && d.Company != p.Company && p.Axis != "TRANSFER" {
		return false
	}
	return d.permittedTarget(p.Company) && d.validExemption(p.Axis)
}

// validExemption 只有已核准的劳务调动可使用本入口免占，不能夹带无效原因。
func (d *TransferTarget) validExemption(axis string) bool {
	if !d.SeatExempt {
		return d.ExemptRef == nil
	}
	return axis == "TRANSFER" && d.Relation == "LABOR" && d.ExemptRef != nil && *d.ExemptRef > 0
}

// permittedTarget 原始调动不得夹带另一份入职的审批依据，跨雇主接收另验工号和状态。
func (d *TransferTarget) permittedTarget(company string) bool {
	if d.Service != "" || d.Authority != "" || d.Org != "" || d.Attendance != "" || d.State != "" || d.Revision != "" || d.Source != "" || d.Version != "" || d.Book != "" || d.Arrival != "" {
		return false
	}
	// 接收方必须给出每类责任的独立依据。
	if !keys(d.Operator, d.Legal, d.Declarant, d.Center, d.Calendar, d.Position, d.Quota, d.PayGroup, d.Payor, d.Worksite) {
		return false
	}
	return d.targetNumber(company)
}

// targetNumber 跨雇主按目标公司受理，旧批准件已有工号也只核验原文格式。
func (d *TransferTarget) targetNumber(company string) bool {
	if d.Company == company {
		return d.StaffNo == "" && d.Status == ""
	}
	return (d.StaffNo == "" || keys(d.StaffNo)) && (d.Status == "PROBATION" || d.Status == "REGULAR")
}
