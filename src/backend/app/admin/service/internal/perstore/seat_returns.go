// 依据预占原修订计算可退差额，具体落库由席位与号额共同事务完成。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// SeatReturn 提供待退行及写入前必须重核的版本。
type SeatReturn struct {
	ID      int64 // 原席位行
	Version int64 // 锁定读取时的版本
}

// SeatReturns 仅选择本次审批新增且未转实的行，不读取已替代历史。
func SeatReturns(tenant, revision int64, rows []*ent.HcmPerSeat) ([]SeatReturn, error) {
	if tenant < 1 || revision < 1 {
		return nil, orgfacts.ErrInvalid
	}
	return collectSeatReturns(tenant, revision, rows)
}

// collectSeatReturns 先核全部行的归属和状态，存在疑点时不退任何行。
func collectSeatReturns(tenant, revision int64, rows []*ent.HcmPerSeat) ([]SeatReturn, error) {
	var result []SeatReturn
	seen := make(map[int64]bool)
	for _, row := range rows {
		if row == nil || row.TenantID != tenant || row.ID <= 0 || row.Version <= 0 || seen[row.ID] {
			return nil, orgfacts.ErrConflict
		}
		seen[row.ID] = true
		if row.RevisionID != revision || row.SupersededBy != nil || row.State == "USED" || row.State == "RELEASED" {
			continue
		}
		// 未明的占用不得直接当作已经退还。
		if row.State != "HELD" || row.SegmentID != nil || row.ReleasedAt != nil || row.ReleaseRef != nil {
			return nil, orgfacts.ErrConflict
		}
		result = append(result, SeatReturn{row.ID, row.Version})
	}
	return result, nil
}
