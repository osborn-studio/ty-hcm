// 花名册入口只暴露已核准的对象与期限，不能替代查阅时逐行核权。
package directory

import (
	"cmp"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"slices"
	"time"
)

// entryScope 保留一份完整来源的最小可见信息。
type entryScope struct {
	object     string    // 目录叶标识
	restricted bool      // 是否受工资组限制
	until      time.Time // 不含截止时刻
}

// compareEntry 按截止、对象和限制排序，只有相同元组才能折叠。
func compareEntry(a, b entryScope) int {
	if a.restricted != b.restricted {
		if a.restricted {
			return 1
		}
		return -1
	}
	return cmp.Or(a.until.Compare(b.until), cmp.Compare(a.object, b.object))
}

// entryContextValid 拒绝无法确认时效的整份名册，禁止仅丢弃异常项。
func (r personnelRead) entryContextValid() bool {
	if r.q.Actor == "" || r.cat.Version == "" || r.q.At.IsZero() || r.q.Date != r.q.At.Format(time.DateOnly) {
		return false
	}
	items := personnelItems(r.cat)
	// 已核来源必须具有可用的截止和对象。
	for _, row := range r.proof.Rows {
		if rosterReader(items[row.ItemID].Action) && (row.Until.IsZero() || row.ObjectID == "") {
			return false
		}
	}
	return true
}

// entryScopes 沿用当前快照的空筛选判定，绝不读取员工名单。
func (r personnelRead) entryScopes() []entryScope {
	if !r.entryContextValid() {
		return nil
	}
	// 只有完整的名册行可以提供入口。
	permits, err := r.rosterPermits(&api.PersonnelRosterQuery{})
	if err != nil {
		return nil
	}
	return sortedEntryScopes(permits, r.q.At)
}

// sortedEntryScopes 按账套日历截断每份授权并去重。
func sortedEntryScopes(permits []rosterPermit, at time.Time) []entryScope {
	end := time.Date(at.Year(), at.Month(), at.Day()+1, 0, 0, 0, 0, at.Location())
	var entries []entryScope
	// 备注授权不能提供入口。
	for _, p := range permits {
		if rosterReader(p.Action) {
			until := p.Row.Until
			if end.Before(until) {
				until = end
			}
			entries = append(entries, entryScope{p.Row.ObjectID, p.Row.Group != "", until.UTC()})
		}
	}
	slices.SortFunc(entries, compareEntry)
	return slices.Compact(entries)
}
