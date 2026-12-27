package perroll

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// 错误按业务分类返回，不回显账套、人员或来源的具体信息。
var (
	// ErrInvalidWindow 表示月份、时区或半开日期窗口不是严格有效的输入。
	ErrInvalidWindow = errors.New("月份、时区或日期窗口无效")
	// ErrMissingBook 表示没有任何非汇总账套覆盖切片。
	ErrMissingBook = errors.New("缺失主核算账套")
	// ErrPartialBook 表示非汇总账套只覆盖切片的一部分。
	ErrPartialBook = errors.New("主核算账套仅部分覆盖")
	// ErrOverlapBook 表示多个非汇总账套在切片内的同一天同时负责。
	ErrOverlapBook = errors.New("主核算账套重叠")
)

// Window 表示按业务日的半开日期区间，含起不含止。
type Window struct {
	// From 是首个生效日，格式为 YYYY-MM-DD。
	From string
	// Until 是首个失效日，格式为 YYYY-MM-DD；为空表示持续。
	Until string
}

// valid 校验半开窗口：起日必填，空止日表示持续，非空止日须晚于起日。
func (w Window) valid() bool {
	// 日期同为固定格式时，字符串先后即日历先后。
	return validDay(w.From) && (w.Until == "" || validDay(w.Until) && w.From < w.Until)
}

// overlaps 判断两个半开窗口是否在同一天相交，空止日表示持续。
func (w Window) overlaps(other Window) bool {
	return (w.Until == "" || other.From < w.Until) && (other.Until == "" || w.From < other.Until)
}

// Month 将 YYYY-MM 月份换算为自然月的半开日期窗口，时区必须是明确的 IANA 名称。
func Month(month, zone string) (Window, error) {
	window, err := monthWindow(month)
	// 月份必须是正年份的严格 YYYY-MM。
	if err != nil {
		return Window{}, err
	}
	// 自然月的业务日不随时区偏移改变，时区只用于拒绝空名称、本机别名和未知时区。
	if !validZone(zone) {
		return Window{}, ErrInvalidWindow
	}
	return window, nil
}

// monthWindow 将严格 YYYY-MM 月份换算为当月首日至下月首日的半开窗口。
func monthWindow(month string) (Window, error) {
	first, err := time.Parse("2006-01", month)
	// 回写结果必须一致，排除零年及非补零输入。
	if err != nil || first.Year() <= 0 || first.Format("2006-01") != month {
		return Window{}, ErrInvalidWindow
	}
	// 下月首日由日历月推进得到，仍须是严格的四位数年份日期。
	until := first.AddDate(0, 1, 0).Format(time.DateOnly)
	if !validDay(until) {
		return Window{}, ErrInvalidWindow
	}
	return Window{From: month + "-01", Until: until}, nil
}

// validDay 严格校验正年份的 YYYY-MM-DD 公历日期。
func validDay(day string) bool {
	parsed, err := time.Parse(time.DateOnly, day)
	// 回写结果必须一致，排除零年、非补零及不存在的日期。
	return err == nil && parsed.Year() > 0 && parsed.Format(time.DateOnly) == day
}

// validZone 要求可解析的明确 IANA 时区，空名称和本机别名不能替代账套时区。
func validZone(zone string) bool {
	// 不允许回退到 UTC 或运行机器的默认时区。
	if zone == "" || zone == "Local" {
		return false
	}
	// 时区名称必须能由运行环境的时区数据解析。
	_, err := time.LoadLocation(zone)
	return err == nil
}

// Parts 求月份与任职段的交集，再按全部来源的起止日切片，结果按日期升序。
func Parts(month string, segment Window, bounds []Window) ([]Window, error) {
	window, err := monthWindow(month)
	// 月份必须是正年份的严格 YYYY-MM。
	if err != nil {
		return nil, err
	}
	// 任职段与每个来源都须严格有效，空止日表示持续。
	if !segment.valid() || !validWindows(bounds) {
		return nil, ErrInvalidWindow
	}
	return cutWindow(window, segment, bounds), nil
}

// validWindows 核对每个来源都是严格有效的半开窗口。
func validWindows(windows []Window) bool {
	for _, window := range windows {
		// 任一来源无效即整体拒绝，与是否和月份相交无关。
		if !window.valid() {
			return false
		}
	}
	return true
}

// cutWindow 先裁出月界与任职段的交集，再以落在其中的来源起止日切片。
func cutWindow(window Window, segment Window, bounds []Window) []Window {
	span := Window{From: max(segment.From, window.From), Until: segment.Until}
	// 空止日或超出下月首日的任职段都裁到月界。
	if span.Until == "" || span.Until > window.Until {
		span.Until = window.Until
	}
	// 任职段与月份不相交时返回空切片，不产生零长切片。
	if span.From >= span.Until {
		return []Window{}
	}
	return splitAt(span, cutPoints(span, bounds))
}

// cutPoints 收集严格位于交集内部的来源起止日，排序去重后作为切片边界。
func cutPoints(span Window, bounds []Window) []string {
	points := make([]string, 0, len(bounds)*2)
	for _, bound := range bounds {
		// 空止日和落在交集两端或之外的日期都不形成新边界。
		for _, point := range [...]string{bound.From, bound.Until} {
			if point > span.From && point < span.Until {
				points = append(points, point)
			}
		}
	}
	slices.Sort(points)
	return slices.Compact(points)
}

// splitAt 按升序边界把交集切成连续、非空的半开切片。
func splitAt(span Window, points []string) []Window {
	edges := append([]string{span.From}, points...)
	edges = append(edges, span.Until)
	parts := make([]Window, 0, len(points)+1)
	// 相邻边界两两成片，单日切片同样保留。
	for index := 1; index < len(edges); index++ {
		parts = append(parts, Window{From: edges[index-1], Until: edges[index]})
	}
	return parts
}

// Book 表示一个账套在一段业务日内的核算责任。
type Book struct {
	// Period 是责任的半开日期区间，空止日表示持续。
	Period Window
	// ID 是账套稳定编号。
	ID int64
	// GroupOnly 表示只用于集团汇总，不取得主核算权。
	GroupOnly bool
}

// Primary 求唯一覆盖完整切片的非汇总账套编号，部分覆盖、重叠和缺失均拒绝。
func Primary(part Window, rows []Book) (int64, error) {
	// 切片必须是有限窗口，每个账套行都须严格有效。
	if part.Until == "" || !part.valid() || !validBooks(rows) {
		return 0, ErrInvalidWindow
	}
	candidates := candidateBooks(part, rows)
	// 没有非汇总账套与切片相交即缺失。
	if len(candidates) == 0 {
		return 0, ErrMissingBook
	}
	return judgeBooks(part, candidates)
}

// validBooks 核对每行的期间都严格有效，非汇总账套还须有正整数编号。
func validBooks(rows []Book) bool {
	for _, row := range rows {
		// 集团汇总只用于排除，不参与核算，其编号不作要求。
		if !row.Period.valid() || (!row.GroupOnly && row.ID <= 0) {
			return false
		}
	}
	return true
}

// candidateBooks 取出与切片相交的非汇总账套副本，并按起日排序。
func candidateBooks(part Window, rows []Book) []Book {
	candidates := make([]Book, 0, len(rows))
	for _, row := range rows {
		// 集团汇总不取得主核算权，不参与主核算核对。
		if !row.GroupOnly && row.Period.overlaps(part) {
			candidates = append(candidates, row)
		}
	}
	// 只排序副本，调用方的行保持原顺序。
	slices.SortFunc(candidates, func(a, b Book) int { return strings.Compare(a.Period.From, b.Period.From) })
	return candidates
}

// judgeBooks 依次按同日重叠、覆盖缺口和账套个数判定唯一主核算。
func judgeBooks(part Window, candidates []Book) (int64, error) {
	// 任意两行在同一天同时负责时责任不唯一，同一账套的重复或重叠行同样拒绝。
	if booksOverlap(candidates) {
		return 0, ErrOverlapBook
	}
	// 切片内有未被任何非汇总账套覆盖的业务日。
	if !booksCover(part, candidates) {
		return 0, ErrPartialBook
	}
	// 相邻的多个账套共同覆盖时没有任何账套覆盖完整切片。
	first := candidates[0].ID
	if slices.ContainsFunc(candidates[1:], func(row Book) bool { return row.ID != first }) {
		return 0, ErrPartialBook
	}
	return first, nil
}

// booksOverlap 判断相交账套中是否有两行在同一天同时负责，不区分是否同一账套。
func booksOverlap(candidates []Book) bool {
	for index, row := range candidates {
		// 每行只与其后的行比较，避免同一对重复核对。
		for _, other := range candidates[index+1:] {
			// 同一账套的重复或重叠行与不同账套重叠一样使责任不唯一；相邻不相交不触发。
			if row.Period.overlaps(other.Period) {
				return true
			}
		}
	}
	return false
}

// booksCover 判断按起日排序的账套是否无缝覆盖整个切片。
func booksCover(part Window, candidates []Book) bool {
	cursor := part.From
	for _, row := range candidates {
		// 当前行起日晚于已覆盖位置说明中间存在缺口。
		if row.Period.From > cursor {
			return false
		}
		// 空止日表示持续到切片末尾，之后无需再核对。
		if row.Period.Until == "" {
			return true
		}
		// 推进已连续覆盖的位置。
		cursor = max(cursor, row.Period.Until)
	}
	// 覆盖位置到达切片止日才算完整覆盖。
	return cursor >= part.Until
}

// Outside 仅凭可核实的日期判定确定无关的来源。月首零长行和跨界倒置行留给原有校验拒绝。
func (w Window) Outside(month Window) bool {
	if !validDay(w.From) || w.Until != "" && !validDay(w.Until) {
		return false
	}
	if w.From >= month.Until {
		return w.Until == "" || w.Until >= month.Until
	}
	return w.From < month.From && w.Until != "" && w.Until <= month.From
}
