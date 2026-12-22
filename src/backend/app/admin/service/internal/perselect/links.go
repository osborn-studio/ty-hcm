// Package perselect 按来源键与依赖选择独立业务组。
package perselect

import (
	"slices"
)

// Link 使用来源的文本键，不使用表名排序或文件物理位置。
type Link struct{ Person, Job, Kind, Key, Version string }

// linkIndex 按全批来源建索引，避免按行回查数据库。
type linkIndex struct {
	people   map[string]bool
	jobs     map[string]bool
	owner    map[string]string
	cross    map[string]bool
	versions map[[2]string][]string
}

// Conflicts 返回所有相关行的优先错误。
func Conflicts(rows []Link) map[int]string {
	idx := linkIndex{map[string]bool{}, map[string]bool{}, map[string]string{}, map[string]bool{}, map[[2]string][]string{}}
	for _, v := range rows {
		idx.add(v)
	}
	issues := map[int]string{}
	// 依赖可能在后面的工作表，须收完整批后再判定。
	for n, v := range rows {
		if code := idx.issue(v); code != "" {
			issues[n] = code
		}
	}
	return issues
}

// add 来源只需区分首次、同版重复和异版三个状态。
func (i linkIndex) add(v Link) {
	key := [2]string{v.Kind, v.Key}
	if v.Key != "" && v.Version != "" {
		a := i.versions[key]
		if len(a) < 2 || !slices.Contains(a, v.Version) && len(a) == 2 && a[0] == a[1] {
			i.versions[key] = append(a, v.Version)
		}
	}
	i.member(v)
}

// member 先登记人员，再汇总该批雇佣与任职的一致性。
func (i linkIndex) member(v Link) {
	if v.Person == "" {
		return
	}
	if v.Kind == "人员" {
		i.people[v.Person] = true
	}
	if v.Job == "" || v.Kind != "雇佣" && v.Kind != "任职" {
		return
	}
	// 任一雇佣号被不同人员引用时整组待核。
	if owner := i.owner[v.Job]; owner != "" && owner != v.Person {
		i.cross[v.Job] = true
	}
	i.owner[v.Job] = v.Person
	if v.Kind == "雇佣" {
		i.jobs[v.Job] = true
	}
}

// issue 错误次序固定，不随输入行次序发生变化。
func (i linkIndex) issue(v Link) string {
	versions := i.versions[[2]string{v.Kind, v.Key}]
	if len(versions) > 1 {
		if len(versions) > 2 || versions[0] != versions[1] {
			return "VERSION"
		}
		return "DUPLICATE"
	}
	return i.relation(v)
}

// relation 缺少依赖时不允许该人作为独立合格组。
func (i linkIndex) relation(v Link) string {
	if v.Kind != "雇佣" && v.Kind != "任职" {
		return ""
	}
	if i.cross[v.Job] {
		return "CROSS_PERSON"
	}
	// 同组另一行可能在后面的工作表。
	if v.Kind == "任职" && v.Job != "" && !i.jobs[v.Job] {
		return "MISSING_JOB"
	}
	if v.Kind == "雇佣" && v.Person != "" && !i.people[v.Person] {
		return "MISSING_PERSON"
	}
	return ""
}
