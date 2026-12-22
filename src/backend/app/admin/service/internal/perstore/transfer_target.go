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
	Object     string `json:"object"`    // 目录中的接收对象
	Occupancy  string `json:"occupancy"` // 独立名额依据
	StaffNo    string `json:"staffNo"`   // 跨雇主时的接收工号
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
	seat, err := q.ApprovedSeat(ctx, db, d.Occupancy)
	if err != nil {
		return SeatProof{}, err
	}
	if seat.Company != d.Company || seat.Quota != d.Quota || seat.Segment != d.Segment {
		return SeatProof{}, roles.ErrConflict
	}
	return seat, nil
}

// validTransfer 同雇主不改变用工状态和工号，跨雇主须重新明确。
func (p TermProof) validTransfer() bool {
	d := p.Target
	if d == nil || d.Store == p.Store || p.Proof != "" || p.Value != "" || !keys(d.Store, d.Company, d.Object, d.Segment, d.Occupancy, d.Relation) {
		return false
	}
	if d.Service != "" || d.Authority != "" || d.Org != "" || d.Attendance != "" || d.State != "" || d.Revision != "" || d.Source != "" || d.Version != "" || d.Book != "" || d.Arrival != "" {
		return false
	}
	// 接收方必须给出每类责任的独立依据。
	if !keys(d.Operator, d.Legal, d.Declarant, d.Center, d.Calendar, d.Position, d.Quota, d.PayGroup, d.Payor, d.Worksite) {
		return false
	}
	if d.Company == p.Company {
		return d.StaffNo == "" && d.Status == ""
	}
	return keys(d.StaffNo) && (d.Status == "PROBATION" || d.Status == "REGULAR")
}
