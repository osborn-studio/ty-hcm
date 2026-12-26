// 追溯核算只生成相交期间，原行待执行时按核准清单追加替代。
package per

import (
	"maps"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// FullTimeSeats 将同一工作的全部在岗及历史段裁到类型变更期，不修改试用状态。
func FullTimeSeats(impact orgfacts.Period, jobs []SeatNeed) ([]SeatNeed, error) {
	if !validWindow(impact) {
		return nil, orgfacts.ErrInvalid
	}
	result, primary, err := fullTimeJobs(impact, jobs)
	if err != nil {
		return nil, err
	}
	// 主岗必须完整贯穿变更期，含无界末段。
	if err = (EmploymentWindow{Period: impact}).contiguous(primary); err != nil {
		return nil, err
	}
	return result, nil
}

// fullTimeJobs 收集需补足的主岗和兼岗原始交集。
func fullTimeJobs(impact orgfacts.Period, jobs []SeatNeed) ([]SeatNeed, []orgfacts.Period, error) {
	var result []SeatNeed
	var primary []orgfacts.Period
	for _, q := range jobs {
		if _, err := q.required(); err != nil {
			return nil, nil, err
		}
		if q.Kind == "SECONDMENT" || !intersectsWindow(impact, q.Period) {
			continue
		}
		// 只排除支援和不相交的期间，不能按今天是否仍在岗过滤。
		q.Period = q.intersection(impact)
		q.Scope, q.Labor, q.Exempt, q.Reason = orgfacts.Period{}, false, false, ""
		if q.Kind == "PRIMARY" {
			primary = append(primary, q.Period)
		}
		result = append(result, q)
	}
	return result, primary, nil
}

// intersection 只在确认相交后取交集，空上界表示无穷。
func (q SeatNeed) intersection(p orgfacts.Period) orgfacts.Period {
	p.From = max(p.From, q.Period.From)
	if p.Until == "" || q.Period.Until != "" && q.Period.Until < p.Until {
		p.Until = q.Period.Until
	}
	return p
}

// CheckSeatReplacement 对照原有加新增和替代后加退还两边的逐单位覆盖，不接受重叠或遗漏。
func CheckSeatReplacement(before, after []SeatPart, d SeatDelta) error {
	left, right := make(map[SeatPart]int), make(map[SeatPart]int)
	// 原行和换岗新增会在同一天并存，分别核各自清单内部的唯一性。
	if err := seatEdges(left, before, d.Add); err != nil {
		return err
	}
	if err := seatEdges(right, after, d.Release); err != nil {
		return err
	}
	if !maps.Equal(left, right) {
		return orgfacts.ErrConflict
	}
	return nil
}

// seatEdges 核清每份清单内部重叠后，以起止事件核对覆盖差。
func seatEdges(edges map[SeatPart]int, sets ...[]SeatPart) error {
	for _, rows := range sets {
		for i, row := range rows {
			if row.Job == "" || row.Quota == "" || row.Unit < 1 || !validWindow(row.Period) {
				return orgfacts.ErrInvalid
			}
			if row.overlaps(rows[:i]) {
				return orgfacts.ErrConflict
			}
			row.edge(edges, row.Period.From, 1)
			// 无界末段不伪造截止事件。
			if row.Period.Until != "" {
				row.edge(edges, row.Period.Until, -1)
			}
		}
	}
	return nil
}

// edge 相邻版本在同一天的收放相抵，只留下真实变化点。
func (s SeatPart) edge(edges map[SeatPart]int, day string, sign int) {
	s.Period = orgfacts.Period{From: day}
	edges[s] += sign
	if edges[s] == 0 {
		delete(edges, s)
	}
}

// overlaps 原行与新增不能同时占同岗或同额度单位。
func (s SeatPart) overlaps(rows []SeatPart) bool {
	for _, r := range rows {
		if (r.Job == s.Job || r.Quota == s.Quota && r.Unit == s.Unit) && intersectsWindow(r.Period, s.Period) {
			return true
		}
	}
	return false
}
