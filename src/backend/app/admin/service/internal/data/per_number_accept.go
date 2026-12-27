// 受理使用锁内数据库时钟。补登只校验原始顺序，不生成替代历史。
package data

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// lockedAcceptance 在企业锁和号段锁内取数据库真实时刻。时钟倒退或同微秒须重取，不改历史。
func lockedAcceptance(ctx context.Context, tx *ent.Tx, s *ent.HcmPerSeries) (time.Time, error) {
	var times []struct {
		At    time.Time  `json:"at"`    // 当前真实时刻
		Prior *time.Time `json:"prior"` // 本公司最后一笔受理
	}
	err := tx.HcmPerNumberHold.Query().Where(hcmpernumberhold.TenantID(s.TenantID), hcmpernumberhold.SeriesID(s.ID)).
		Modify(func(q *sql.Selector) {
			q.SelectExpr(sql.Expr("clock_timestamp() AS at"), sql.Expr("max(accepted_at) AS prior"))
		}).Scan(ctx, &times)
	if err != nil {
		return time.Time{}, err
	}
	// 不用事务开始时刻，锁竞争时它可能早于已提交的受理。
	if len(times) != 1 || times[0].At.IsZero() || times[0].Prior != nil && !times[0].At.After(*times[0].Prior) {
		return time.Time{}, perstore.ErrSeriesChanged
	}
	return times[0].At, nil
}

// checkLegacyOrder 仅补登旧证据时核实原序，已结束记录仍占用序号。
func checkLegacyOrder(rows []*ent.HcmPerNumberHold, missing map[int64]perstore.NumberCandidate) error {
	if len(missing) == 0 {
		return nil
	}
	all := make(map[int64]perstore.NumberCandidate, len(rows)+len(missing))
	for _, h := range rows {
		all[h.AcceptSeq] = perstore.NumberCandidate{Seq: h.AcceptSeq, At: h.AcceptedAt, AcceptNo: h.AcceptNo}
	}
	// 已占序直接回业务冲突，避免批量写入后才触发唯一键。
	for _, item := range missing {
		if _, used := all[item.Seq]; used {
			return perstore.ErrSeriesChanged
		}
		item.At = item.At.Truncate(time.Microsecond)
		all[item.Seq] = item
	}
	return verifyLegacySequence(all)
}

// verifyLegacySequence 旧证据无法按原时刻和可证唯一受理号连续还原时保持待核。
func verifyLegacySequence(all map[int64]perstore.NumberCandidate) error {
	var last perstore.NumberCandidate
	for i := int64(1); i <= int64(len(all)); i++ {
		item, ok := all[i]
		if !ok || item.At.Before(last.At) || item.At.Equal(last.At) && item.AcceptNo <= last.AcceptNo {
			return perstore.ErrSeriesChanged
		}
		last = item
	}
	return nil
}
