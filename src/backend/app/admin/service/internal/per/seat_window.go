// 先在全部变更日切片，再从同一岗位可用的稳定单位中选择。
package per

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// seatWindow 核准上限和占用在单个切片内保持不变。
type seatWindow struct {
	period orgfacts.Period // 一段恒定的业务日
	limit  int32           // 核准数
	own    int32           // 本工作已经覆盖的单位
	busy   map[int32]bool  // 其他有效实占、预留和本批已分配的单位
}

// reserve 同岗先找贯穿各片的单位，无贯穿时才按片选取。
func (d *SeatDelta) reserve(q SeatNeed, limits []SeatLimit, rows []SeatPart) error {
	windows, err := q.windows(limits, slices.Concat(rows, d.Add))
	if err != nil {
		return err
	}
	return d.allocate(q, limits, windows)
}

// allocate 同一需求的各切片先核已有预留，再选择空单位。
func (d *SeatDelta) allocate(q SeatNeed, limits []SeatLimit, windows []seatWindow) error {
	preferred := commonUnit(windows)
	// 同一版内连续选择同单位的切片可以合并。
	first := len(d.Add)
	for _, w := range windows {
		if w.own != 0 {
			d.Keep = append(d.Keep, SeatPart{q.Job, q.Quota, w.own, w.period})
			continue
		}
		// 没有可保留的原单位时优先选择可贯穿的空闲单位。
		unit := w.selectUnit(preferred)
		if unit == 0 {
			return &SeatGap{q.Quota, w.period, orgfacts.ErrConflict}
		}
		next := SeatPart{Job: q.Job, Quota: q.Quota, Period: w.period, Unit: unit}
		d.addPart(next, first, limits)
	}
	return nil
}

// addPart 只合并同一需求和同一容量版本内的连续片。
func (d *SeatDelta) addPart(next SeatPart, first int, limits []SeatLimit) {
	if len(d.Add) > first {
		last := &d.Add[len(d.Add)-1]
		if last.Unit == next.Unit && last.Period.Until == next.Period.From && !newCapacity(next, limits) {
			last.Period.Until = next.Period.Until
			return
		}
	}
	d.Add = append(d.Add, next)
}

// newCapacity 版本更替时即使额度相同也分别留证。
func newCapacity(next SeatPart, limits []SeatLimit) bool {
	for _, l := range limits {
		if l.Quota == next.Quota && l.Period.From == next.Period.From {
			return true
		}
	}
	return false
}

// windows 在全部有效版本和占用的交界日上核算。
func (q SeatNeed) windows(limits []SeatLimit, rows []SeatPart) ([]seatWindow, error) {
	parts, err := timelineParts(q.Period, q.bounds(limits, rows))
	if err != nil {
		return nil, err
	}
	var windows []seatWindow
	// 逐片检查容量及占用，记录第一个无法覆盖的日期。
	for _, part := range parts {
		q.Period = part
		w, err := q.window(limits, rows)
		if err != nil {
			return nil, &SeatGap{q.Quota, part, err}
		}
		windows = append(windows, w)
	}
	return windows, nil
}

// bounds 不逐日展开长期期间。
func (q SeatNeed) bounds(limits []SeatLimit, rows []SeatPart) []orgfacts.Period {
	var bounds []orgfacts.Period
	for _, l := range limits {
		if l.Quota == q.Quota {
			bounds = append(bounds, l.Period)
		}
	}
	for _, s := range rows {
		if s.Quota == q.Quota {
			bounds = append(bounds, s.Period)
		}
	}
	return bounds
}

// window 排除重号、已占高位无法承接等存量冲突。
func (q SeatNeed) window(limits []SeatLimit, rows []SeatPart) (seatWindow, error) {
	n, err := q.limit(limits)
	if err != nil {
		return seatWindow{}, err
	}
	w := seatWindow{period: q.Period, limit: n, busy: make(map[int32]bool)}
	for _, s := range rows {
		if s.Quota != q.Quota || !intersectsWindow(s.Period, q.Period) {
			continue
		}
		// 范围内出现无效单位时不能当作空闲。
		if s.Job == "" || s.Unit < 1 || s.Unit > n || w.busy[s.Unit] {
			return seatWindow{}, orgfacts.ErrConflict
		}
		if err = w.occupy(q.Job, s); err != nil {
			return seatWindow{}, err
		}
	}
	return w, nil
}

// commonUnit 取核准上限交集和忙碌单位并集，优先贯穿全段。
func commonUnit(windows []seatWindow) int32 {
	busy := make(map[int32]bool)
	n := windows[0].limit
	for _, w := range windows {
		n = min(n, w.limit)
		for unit := range w.busy {
			busy[unit] = true
		}
	}
	return freeUnit(n, busy)
}

// freeUnit 只扫描到第一个空号，避免按大额上限申请数组及末位溢出。
func freeUnit(n int32, busy map[int32]bool) int32 {
	for i := int32(1); i <= n; i++ {
		if !busy[i] {
			return i
		}
		if i == n {
			break
		}
	}
	return 0
}

// occupy 同一岗位同一日已经占用的单位只能有一个。
func (w *seatWindow) occupy(job string, s SeatPart) error {
	if s.Job == job {
		if w.own != 0 {
			return orgfacts.ErrConflict
		}
		w.own = s.Unit
	}
	w.busy[s.Unit] = true
	return nil
}

// selectUnit 贯穿单位不足时再按片取空位。
func (w seatWindow) selectUnit(preferred int32) int32 {
	if preferred != 0 {
		return preferred
	}
	return freeUnit(w.limit, w.busy)
}
