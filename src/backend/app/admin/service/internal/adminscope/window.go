// 授权时段与业务日：含起点、不含终点，撤销只缩短，业务日按账套的 IANA 时区换算。
package adminscope

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// live 判断授权时段在核验时刻有效：含起点、不含终点，撤销时刻到达即失效。
func live(from, until time.Time, revoked *time.Time, at time.Time) bool {
	// 尚未到达起点或已到达终点均无效。
	if at.Before(from) || !at.Before(until) {
		return false
	}
	// 撤销时刻到达即失效，尚未到达的预约撤销不影响当前。
	return revoked == nil || at.Before(*revoked)
}

// endOf 返回实际结束时刻：撤销早于截止时以撤销为准，撤销不能延长有效期。
func endOf(until time.Time, revoked *time.Time) time.Time {
	// 撤销只缩短有效期。
	if revoked != nil && revoked.Before(until) {
		return *revoked
	}
	return until
}

// earliest 取多个失效时刻中最早的一个。
func earliest(times ...time.Time) time.Time {
	first := times[0]
	// 逐项保留更早的时刻。
	for _, t := range times[1:] {
		// 只保留更早的失效时刻。
		if t.Before(first) {
			first = t
		}
	}
	return first
}

// zone 返回账套的 IANA 业务时区；空串、Local 或无法识别的名称都不能判定业务日。
func zone(b *ent.HcmBook) (*time.Location, bool) {
	// 空串会被当作 UTC、Local 随宿主机变化，都不是明确的 IANA 名称。
	if b.TimeZone == "" || b.TimeZone == "Local" {
		return nil, false
	}
	loc, err := time.LoadLocation(b.TimeZone)
	// 无法识别的名称同样不能使用。
	return loc, err == nil
}

// calendar 取自然日，丢弃时刻和时区。
func calendar(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// nextDay 返回指定自然日在账套时区的次日零点，业务日含首尾因此到此为止。
func nextDay(last time.Time, loc *time.Location) time.Time {
	return time.Date(last.Year(), last.Month(), last.Day()+1, 0, 0, 0, 0, loc)
}

// dated 成员范围业务日含首尾：核验时刻所属自然日必须落在起止业务日之间。
func dated(sc *ent.HcmMemberScope, day time.Time) bool {
	return !day.Before(calendar(sc.DateFrom)) && !day.After(calendar(sc.DateTo))
}
