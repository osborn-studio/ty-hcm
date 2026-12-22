// 增量及缺失分开记录，便于核对原始身份、分配、在途指令和审计。
package reconcile

import (
	"cmp"
	"slices"
)

// Report 只包含定位信息。无有效基线时禁止把空报告当作通过。
type Report struct {
	Conflicts  []Key // 目录归属或分配与平台成员角色冲突
	Pending    []Key // 当前未决命令、任务和执行
	Added      []Key // 冻结后新增
	Missing    []Key // 原有记录丢失
	Changed    []Key // 同编号内容有变化
	comparable bool  // 两份快照来自同一模式
}

// Compare 比较完整数据，不依赖总数是否相同。
func Compare(before, after Snapshot) Report {
	r := Report{Pending: slices.Clone(after.pending), Conflicts: slices.Clone(after.conflicts),
		comparable: before.schema != "" && before.schema == after.schema && len(before.rows) > 0 && len(after.rows) > 0}
	// 先检查丢失和同编号变更。
	for k, old := range before.rows {
		if now, ok := after.rows[k]; !ok {
			r.Missing = append(r.Missing, k)
		} else if now != old {
			r.Changed = append(r.Changed, k)
		}
	}
	// 再列出新增记录，不把本轮新增混为原有事实。
	for k := range after.rows {
		if _, ok := before.rows[k]; !ok {
			r.Added = append(r.Added, k)
		}
	}
	return r.ordered()
}

// ordered 使用固定顺序输出三个方向的差异，方便重跑比较。
func (r Report) ordered() Report {
	sortKeys(r.Added)
	sortKeys(r.Missing)
	sortKeys(r.Changed)
	return r
}

// sortKeys 使差异表按表名及主键稳定排序。
func sortKeys(keys []Key) {
	slices.SortFunc(keys, func(a, b Key) int {
		return cmp.Or(cmp.Compare(a.Table, b.Table), cmp.Compare(a.ID, b.ID))
	})
}

// CanRestore 有新增、丢失或修改时禁止直接用旧副本覆盖。
func (r Report) CanRestore() bool {
	return r.comparable && len(r.Conflicts) == 0 && len(r.Added)+len(r.Changed)+len(r.Missing) == 0
}

// CanSwitch 仅表示数据对账条件，不能替代人工业务验收。
func (r Report) CanSwitch() bool {
	return r.CanRestore() && len(r.Pending) == 0
}
