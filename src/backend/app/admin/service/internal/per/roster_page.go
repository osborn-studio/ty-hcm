// 先按获权范围统计，再按稳定键分页。待入职和历史原单不增加实际任职人数。
package per

import (
	"cmp"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
)

// RosterItem 只含内部统计用键和可排序字段。
type RosterItem struct {
	Key, Store                  string // 安全行键和所属门店
	Person, Employment, Segment string // 正式事实维度
	Sort                        string // 已授权排序值
}

// RosterPage 分页前按各自口径去重。
type RosterPage struct {
	Keys                                 []string // 页内有序行
	Total, People, Employments, Segments int      // 获权统计
}

// RosterQuery 粒度为空时默认每个事实段一行。
type RosterQuery struct {
	Stores     map[string]bool // 最终获权门店
	Page, Size int             // 从一开始
	Desc       bool            // 降序
	Grain      string          // 人员、雇佣、任职段
}

// Select 不修改原始顺序，部分可见时统计仅使用实际命中行。
func (q RosterQuery) Select(rows []RosterItem) (RosterPage, error) {
	if len(q.Stores) == 0 {
		return RosterPage{}, roles.ErrForbidden
	}
	if q.Size < 0 || q.Size > 100 || q.Page < 0 {
		return RosterPage{}, roles.ErrInvalid
	}
	// 统计前剔除未获权门店。
	visible, err := q.sorted(rows)
	if err != nil {
		return RosterPage{}, err
	}
	distinct, counts := q.group(visible)
	counts.Total = len(distinct)
	return q.slice(distinct, counts), nil
}

// slice 超出末页时保留总数。
func (q RosterQuery) slice(distinct []string, counts RosterPage) RosterPage {
	counts.Keys = rosterWindow(distinct, q.Page, q.Size)
	return counts
}

// rosterWindow 新旧名册共用同一分页边界，算偏移前排除超大页码。
func rosterWindow[T any](rows []T, page, size int) []T {
	page = max(1, page)
	if size == 0 {
		size = 20
	}
	if len(rows) == 0 || page-1 > (len(rows)-1)/size {
		return nil
	}
	start := (page - 1) * size
	return rows[start:min(start+size, len(rows))]
}

// Window 只切已校验条件、已排序并按人去重的结果。
func (l DailyList) Window(page, size int) []DailyLine {
	if size < 0 || size > 100 || page < 1 {
		return nil
	}
	return rosterWindow(l.Lines, page, size)
}

// sorted 未授权行不参与校验和排序，避免向调用方暴露隐藏记录。
func (q RosterQuery) sorted(rows []RosterItem) ([]RosterItem, error) {
	seen := map[string]bool{}
	var out []RosterItem
	for _, r := range rows {
		if !q.Stores[r.Store] {
			continue
		}
		empty := r.Person == "" && r.Employment == "" && r.Segment == ""
		if r.Key == "" || r.Store == "" || seen[r.Key] || !empty && (r.Person == "" || r.Employment == "" || r.Segment == "") {
			return nil, roles.ErrConflict
		}
		seen[r.Key] = true
		out = append(out, r)
	}
	// 同值时始终按稳定号升序。
	slices.SortFunc(out, q.compare)
	return out, nil
}

// compare 同值的次序不受升降序影响。
func (q RosterQuery) compare(a, b RosterItem) int {
	c := cmp.Compare(a.Sort, b.Sort)
	if c == 0 {
		return cmp.Compare(a.Key, b.Key)
	}
	if q.Desc {
		return -c
	}
	return c

}

// group 同一雇佣允许跨多段，选择稳定顺序中首个可见代表行。
func (q RosterQuery) group(rows []RosterItem) ([]string, RosterPage) {
	people, jobs, segments := map[string]bool{}, map[string]bool{}, map[string]bool{}
	var keys []string
	for _, r := range rows {
		if r.Person == "" {
			keys = append(keys, r.Key)
			continue
		}
		// 在写入本行之前核对当前粒度。
		repeat := q.repeated(people[r.Person], jobs[r.Employment], segments[r.Segment])
		// 统计不随粒度、页码和排序方式改变。
		people[r.Person], jobs[r.Employment], segments[r.Segment] = true, true, true
		if !repeat {
			keys = append(keys, r.Key)
		}
	}
	return keys, RosterPage{People: len(people), Employments: len(jobs), Segments: len(segments)}
}

// repeated 仅按本次选择的一个口径去重。
func (q RosterQuery) repeated(person, job, segment bool) bool {
	switch q.Grain {
	case "PERSON":
		return person
	case "EMPLOYMENT":
		return job
	default:
		return segment
	}
}

// SelectAll 与 Select 共用同一可见性校验、稳定排序和粒度去重，但不分页，供导出按原筛选和排序输出全部获权行。
func (q RosterQuery) SelectAll(rows []RosterItem) (RosterPage, error) {
	if len(q.Stores) == 0 {
		return RosterPage{}, roles.ErrForbidden
	}
	// 复用同一套可见性校验与稳定次键排序。
	visible, err := q.sorted(rows)
	if err != nil {
		return RosterPage{}, err
	}
	// 复用同一粒度去重，一次给出全部有序行键，统计口径与分页一致。
	keys, counts := q.group(visible)
	counts.Total = len(keys)
	counts.Keys = keys
	return counts, nil
}
