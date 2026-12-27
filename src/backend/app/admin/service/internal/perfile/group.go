// 跨表分组只按同一来源中的人员及业务键，无关文件格式。
package perfile

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/perselect"
	"maps"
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
	g.Digest = sortedDigest(g.Key, parts)
}

// sortedDigest 对原件及身份两层分别排序，重传换行不影响同一业务内容。
func sortedDigest(key string, parts []string) string {
	slices.Sort(parts)
	return hashValue([]any{key, parts})
}

// link 每一行的真实来源必须可回查。
func (r Row) link() perselect.Link {
	v := r.Values
	return perselect.Link{Person: v["人员号"], Job: v["雇佣号"], Kind: r.Tab, Key: v["来源键"], Version: v["来源版本"]}
}

// Sum 显式清除和空白不产生相同摘要。
func (r Row) Sum() string { return hashValue([]any{r.Tab, r.Values, r.Clear}) }

// CloneRows 逐行隔离核验服务的工作副本，避免归一输入时改写原件和问题位置。
func CloneRows(rows []Row) []Row {
	out := slices.Clone(rows)
	// 行值和问题清单分别持有可写数据，浅拷贝无法保护原件。
	for i, r := range rows {
		out[i].Values = maps.Clone(r.Values)
		out[i].Issues = slices.Clone(r.Issues)
	}
	return out
}

// hashValue 只编码已限定的字符串、数组及字段映射。
func hashValue(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// ImportIdentity 由登记、本人和公司原号批量核实，账套取真实工作。
type ImportIdentity struct {
	Subject string // 已核人员或登记的稳定主体
	Company string // 已核公司键
	RegKey  string // 新人企业登记号
	StaffNo string // 名单原工号
	Book    int64  // 实际业务账套
}

// Origin 改错前后同一行由业务键回指，登记号不绑定物理行。
func (v ImportIdentity) Origin(tenant int64) string {
	if v.RegKey != "" {
		return hashValue([]any{"REG", tenant, v.RegKey})
	}
	return hashValue([]any{"STAFF", tenant, v.Company, v.StaffNo})
}

// matches 复核服务器结论与本次上传行，未知模板绝不降级。
func (v ImportIdentity) matches(l ImportLayout, row Row) bool {
	if v.Book <= 0 || v.Subject == "" || v.Company == "" || v.Company != row.Values["公司"] {
		return false
	}
	switch l {
	case HireLayout:
		return v.StaffNo == "" && v.RegKey != "" && v.RegKey == row.Values["入职登记号"]
	case OpeningLayout:
		return v.RegKey == "" && v.StaffNo != "" && v.StaffNo == row.Values["原工号"]
	}
	return false
}

// Bind 预检后按企业登记或核实的同一人员成组。保留坏行以阻止默认整批提交。
func (l ImportLayout) Bind(tenant int64, rows []Row, facts map[int]ImportIdentity) ([]Group, error) {
	if tenant < 1 || len(rows) < 1 || len(rows) > MaxRows || l.columns() == nil {
		return nil, ErrFormat
	}
	seen := map[int]bool{}
	buckets := map[string][]Row{}
	for _, r := range rows {
		if r.Line < 2 || seen[r.Line] || r.Tab != string(l) {
			return nil, ErrFormat
		}
		seen[r.Line] = true
		// 只有已有错误的行可以没有核实依据，不能将其改判为新人员。
		key := l.groupKey(tenant, r, facts[r.Line])
		if key == "" {
			return nil, ErrFormat
		}
		buckets[key] = append(buckets[key], r)
	}
	return boundGroups(buckets, facts), nil
}

// boundGroups 沿用原组排序，追加跨账套核实依据。
func boundGroups(buckets map[string][]Row, facts map[int]ImportIdentity) []Group {
	groups := sortedGroups(buckets)
	for i := range groups {
		groups[i].routeDigest(facts)
	}
	return groups
}

// groupKey 未能核实且已有问题的行仅作报告，能识别人组时仍阻断整组。
func (l ImportLayout) groupKey(tenant int64, r Row, v ImportIdentity) string {
	if !v.matches(l, r) && len(r.Issues) == 0 {
		return ""
	}
	if l == HireLayout && r.Values["入职登记号"] != "" {
		return hashValue([]any{"REG", tenant, r.Values["入职登记号"]})
	}
	if l == OpeningLayout && v.Subject != "" {
		return hashValue([]any{"OPENING", tenant, v.Subject})
	}
	return hashValue([]any{"UNVERIFIED", tenant, r.Sum()})
}

// routeDigest 逐行签入已核本人和实际业务账套，仍与文件行号无关。
func (g *Group) routeDigest(facts map[int]ImportIdentity) {
	rows := make([]ImportOriginal, len(g.Rows))
	// 每一行的业务身份只与本行原件成对。
	for i, r := range g.Rows {
		rows[i] = ImportOriginal{Digest: r.Sum(), Identity: facts[r.Line]}
	}
	g.Digest = routeSeal(g.Digest, rows)
}

// ImportOriginal 在受理及重启后用相同的原件摘要和业务身份复核。
type ImportOriginal struct {
	Digest   string         // 冻结的原行摘要
	Identity ImportIdentity // 主库复核的主体及业务账套
}

// ImportDigest 恢复时先核原件集合，再按预检口径复算逐行身份关联。
func ImportDigest(key string, rows []ImportOriginal) string {
	parts := make([]string, len(rows))
	// 不能以当前登记号或公司原号代替原件。
	for i, r := range rows {
		parts[i] = r.Digest
	}
	return routeSeal(sortedDigest(key, parts), rows)
}

// routeSeal 保留原有两层摘要的顺序和结构，防止错配原行与业务身份。
func routeSeal(digest string, rows []ImportOriginal) string {
	parts := make([]string, len(rows))
	// 先关联再排序，互换两行原件不等同于换序。
	for i, r := range rows {
		parts[i] = hashValue([]any{r.Digest, r.Identity})
	}
	return sortedDigest(digest, parts)
}
