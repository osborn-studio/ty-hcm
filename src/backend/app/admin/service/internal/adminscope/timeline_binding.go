// 管理时段人员关联：批量读取关联历史，并按关联起止切分实际覆盖。
package adminscope

import (
	"context"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
)

// loadBindings 一次读取候选账号的全部人员关联，未绑定账号保留空集合。
func (t *timeline) loadBindings(ctx context.Context) (bool, error) {
	ids := make([]int64, 0, len(t.members))
	// 逐项收集候选成员所属账号。
	for _, m := range t.members {
		if m.UserID != nil {
			ids = append(ids, int64(*m.UserID))
		}
	}
	q := t.db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserIDIn(ids...))
	items, err := q.All(ctx)
	// 关联读取失败不得退回无关联身份。
	if err != nil {
		return true, err
	}
	t.bindings = make(map[int64][]*ent.HcmPersonBinding, len(t.members))
	// 按账号归档当前、历史及已知未来关联。
	for _, row := range items {
		t.bindings[row.UserID] = append(t.bindings[row.UserID], row)
	}
	return false, nil
}

// bindingPeriods 按关联边界切分区间；固定关联须唯一命中，无关联分配须避开所有关联。
func bindingPeriods(p period, rows []*ent.HcmPersonBinding, fixed *int64) []period {
	points := bindingBoundaries(p, rows)
	parts := make([]period, 0, len(points))
	// 逐段核对关联数量和固定标识，端点本身按含起不含终处理。
	for i := 1; i < len(points); i++ {
		part := period{start: points[i-1], end: points[i]}
		if bindingAllowed(part.start, rows, fixed) {
			parts = append(parts, part)
		}
	}
	return coalesced(parts)
}

// bindingBoundaries 收集原区间及所有落在其中的关联起止时刻并排序去重。
func bindingBoundaries(p period, rows []*ent.HcmPersonBinding) []time.Time {
	points := []time.Time{p.start, p.end}
	// 只把位于原区间内部的关联边界加入切点。
	for _, row := range rows {
		points = appendBoundary(points, p, row.BoundAt)
		if row.EndedAt != nil {
			points = appendBoundary(points, p, *row.EndedAt)
		}
	}
	slices.SortFunc(points, func(a, b time.Time) int { return a.Compare(b) })
	return slices.CompactFunc(points, func(a, b time.Time) bool { return a.Equal(b) })
}

// appendBoundary 将严格位于区间内部的边界加入切点集合。
func appendBoundary(points []time.Time, p period, moment time.Time) []time.Time {
	// 区间端点已经存在，外部时刻不影响本次覆盖。
	if moment.After(p.start) && moment.Before(p.end) {
		return append(points, moment)
	}
	return points
}

// bindingAllowed 判断时刻的关联状态是否适用于分配。
func bindingAllowed(at time.Time, rows []*ent.HcmPersonBinding, fixed *int64) bool {
	count, matched := 0, false
	// 统计时刻有效的关联，并核对是否命中分配固定关联。
	for _, row := range rows {
		if bindingLive(row, at) {
			count++
			matched = matched || fixed != nil && row.ID == *fixed
		}
	}
	// 固定分配要求唯一有效关联且标识一致，无关联分配要求完全没有有效关联。
	return fixed != nil && count == 1 && matched || fixed == nil && count == 0
}

// bindingLive 关联含开始时刻、不含结束时刻，空结束表示持续有效。
func bindingLive(row *ent.HcmPersonBinding, at time.Time) bool {
	return !at.Before(row.BoundAt) && (row.EndedAt == nil || at.Before(*row.EndedAt))
}
