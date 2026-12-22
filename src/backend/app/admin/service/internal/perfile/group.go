// 跨表分组只按同一来源中的人员及业务键，无关文件格式。
package perfile

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/perselect"
	"slices"
	"strings"
)

// Group 在私有原件中定位整组，数据库仅保存摘要及安全标识。
type Group struct {
	Key, Digest, Issue string
	Rows               []Row
}

// Bundle 先取完整依赖，再按稳定人员键划分独立提交单位。
func Bundle(domain string, rows []Row) []Group {
	links := make([]perselect.Link, len(rows))
	for i, v := range rows {
		links[i] = v.link()
	}
	conflicts := perselect.Conflicts(links)
	buckets := map[string][]Row{}
	for i, row := range rows {
		// 一行错误即可阻断同人全组，其他人的组独立保留。
		if code := conflicts[i]; code != "" {
			row.add(1, code)
			rows[i] = row
		}
		key := hashValue([]string{domain, links[i].Person})
		buckets[key] = append(buckets[key], row)
	}
	groups := sortedGroups(buckets)
	checkCapacity(groups, rows)
	return groups
}

// checkCapacity 一张首次入职原单只能有一个人员、一个雇佣和一个首次岗位。
func checkCapacity(gs []Group, rows []Row) {
	failed := map[[2]any]bool{}
	for i, g := range gs {
		if g.Issue != "" || !exceedsForm(g.Rows) {
			continue
		}
		gs[i].Issue = "GROUP_LIMIT"
		for _, r := range g.Rows {
			failed[[2]any{r.Tab, r.Line}] = true
		}
	}
	// 不能为处理超限组自行拆单，必须在报告列出受影响的行。
	for i, r := range rows {
		if failed[[2]any{r.Tab, r.Line}] {
			rows[i].add(1, "GROUP_LIMIT")
		}
	}
}

// exceedsForm 历史资料不混入入职单，历史的多行证据统一进行复核。
func exceedsForm(rows []Row) bool {
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.Tab] && r.Tab != "历史" {
			return true
		}
		seen[r.Tab] = true
	}
	return seen["历史"] && len(seen) > 1
}

// sortedGroups 保证同一人员的规范内容和提交次序可复现。
func sortedGroups(buckets map[string][]Row) []Group {
	groups := make([]Group, 0, len(buckets))
	for key, rows := range buckets {
		g := Group{Key: key, Rows: rows}
		g.seal()
		groups = append(groups, g)
	}
	slices.SortFunc(groups, func(a, b Group) int { return strings.Compare(a.Key, b.Key) })
	return groups
}

// seal 行位置只在错误文件使用，不纳入业务摘要。
func (g *Group) seal() {
	parts := make([]string, len(g.Rows))
	for i, row := range g.Rows {
		parts[i] = row.Sum()
		if len(row.Issues) > 0 && g.Issue == "" {
			g.Issue = row.Issues[0].Code
		}
	}
	slices.Sort(parts)
	g.Digest = hashValue([]any{g.Key, parts})
}

// link 每一行的真实来源必须可回查。
func (r Row) link() perselect.Link {
	v := r.Values
	return perselect.Link{Person: v["人员号"], Job: v["雇佣号"], Kind: r.Tab, Key: v["来源键"], Version: v["来源版本"]}
}

// Sum 显式清除和空白不产生相同摘要。
func (r Row) Sum() string { return hashValue([]any{r.Tab, r.Values, r.Clear}) }

// hashValue 只编码已限定的字符串、数组及字段映射。
func hashValue(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}
