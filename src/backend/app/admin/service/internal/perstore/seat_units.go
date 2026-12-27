// 旧席位按冻结批准件核对实际单位。业务计数只取一席，原份额不改写。
package perstore

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// SeatScope 是已核准额度对应的唯一雇主和门店。
type SeatScope struct {
	Company string // 额度所属雇主
	Org     int64  // 岗位所在门店
}

// SeatUnits 核准容量与实际使用共用同一对照，结果按席位行索引，不按单位名跨岗复用。
func SeatUnits(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSeat, scopes map[string]SeatScope) (map[int64]int32, error) {
	frozen, err := originalSeats(ctx, tx, rows)
	if err != nil {
		return nil, err
	}
	units := make(map[int64]int32, len(rows))
	for _, row := range rows {
		key := row.UnitKey
		// 唯有原件的单位、数值和岗位归属一致时才认旧版单位序号。
		if strings.HasPrefix(key, "U") || row.Amount != "1" {
			if !scopes[row.QuotaKey].matchesSeat(row, frozen[row.RevisionID]) {
				return nil, orgfacts.ErrConflict
			}
			key = strings.TrimPrefix(key, "U")
		}
		n, err := strconv.ParseInt(key, 10, 32)
		if err != nil || n < 1 || strconv.FormatInt(n, 10) != key {
			return nil, orgfacts.ErrConflict
		}
		units[row.ID] = int32(n)
	}
	return units, nil
}

// originalSeats 只在有旧件时批量读取原修订，不把草稿里填的单位当成已核准映射。
func originalSeats(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSeat) (map[int64]*ent.HcmRevision, error) {
	var ids []int64
	for _, row := range rows {
		if strings.HasPrefix(row.UnitKey, "U") || row.Amount != "1" {
			ids = append(ids, row.RevisionID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	// 当前原单可能已经换版，始终引用占用当时的冻结版本。
	revs, err := tx.HcmRevision.Query().Where(r.TenantID(rows[0].TenantID), r.IDIn(ids...), r.SubmittedAtNotNil(),
		r.ApprovalStateIn("PENDING", "APPROVED")).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	result := make(map[int64]*ent.HcmRevision, len(revs))
	for _, rev := range revs {
		result[rev.ID] = rev
	}
	return result, nil
}

// matchesSeat 冻结快照必须覆盖同账、同日、同段和原份额；无预占的原件必须已有实占。
func (s SeatScope) matchesSeat(row *ent.HcmPerSeat, rev *ent.HcmRevision) bool {
	var snapshot struct {
		Seat SeatProof `json:"seat"` // 受理时冻结的单位和份额
	}
	if rev == nil || rev.BookID != row.OriginBookID || s.Org <= 0 || json.Unmarshal(rev.Snapshot, &snapshot) != nil {
		return false
	}
	a := snapshot.Seat
	if a.Reserve == nil || !*a.Reserve && row.SegmentID == nil || row.SegmentID != nil && rev.ApprovalState != "APPROVED" {
		return false
	}
	return a.Book == strconv.FormatInt(rev.BookID, 10) && a.Company == s.Company && a.Store == strconv.FormatInt(s.Org, 10) && a.matchesUnit(row)
}

// matchesUnit 任何旧额度、日期或数值不一致均回到原单核实。
func (a SeatProof) matchesUnit(row *ent.HcmPerSeat) bool {
	// 只按同额度的明确单位对应，不从 FTE 计算应扣的席位数。
	_, err := per.Quantity(a.Amount)
	return err == nil &&
		a.Quota == row.QuotaKey && a.Unit == row.UnitKey && a.Amount == row.Amount && a.Share == row.ShareKey &&
		a.Segment == row.SegmentNo && a.Arrival == row.ValidFrom.Format(time.DateOnly)
}
