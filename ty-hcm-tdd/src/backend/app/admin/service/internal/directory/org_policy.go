// 组织策略在内存中匹配企业、账套、动作、字段与节点范围。
package directory

import (
	"strings"
	"time"
)

// orgPolicy 描述一条已核准的组织变更策略。
type orgPolicy struct {
	Version  string    `json:"version"`       // 策略版本
	TenantID uint32    `json:"tenantId"`      // 企业编号
	BookID   int64     `json:"bookId,string"` // 账套编号
	RootID   uint32    `json:"rootId"`        // 范围根节点编号
	Children bool      `json:"children"`      // 是否明确包含下级
	Action   string    `json:"action"`        // 变更动作
	Fields   []string  `json:"fields"`        // 允许变更的字段集合
	From     time.Time `json:"from"`          // 有效期起点，包含
	Until    time.Time `json:"until"`         // 有效期终点，不包含
	Approver string    `json:"approver"`      // 审批人员键
	Evidence string    `json:"evidence"`      // 核准证据
}

// policyQuery 描述一次组织变更的策略查询。
type policyQuery struct {
	TenantID uint32    // 企业编号
	BookID   int64     // 账套编号
	Path     []uint32  // 企业根到目标的路径，新增时传父级路径
	Action   string    // 变更动作
	Fields   []string  // 实际变更字段
	At       time.Time // 明确操作时刻
	Actor    string    // 真实操作人员键
}

// matchOrgPolicy 返回唯一符合全部组织变更维度的策略。
func matchOrgPolicy(rows []orgPolicy, q policyQuery) (orgPolicy, bool) {
	// 查询自身必须先满足允许动作和精确字段集合。
	if !allowedPolicyUse(q.Action, q.Fields) {
		return orgPolicy{}, false
	}
	var matched orgPolicy
	count := 0
	// 收集全部命中，不能用首条结果掩盖范围歧义。
	for _, row := range rows {
		if matchesOrgPolicy(row, q) {
			matched = row
			count++
		}
	}
	return matched, count == 1
}

// matchesOrgPolicy 判断单条策略是否满足所有匹配维度。
func matchesOrgPolicy(row orgPolicy, q policyQuery) bool {
	// 企业账套、动作、字段、时刻、节点范围和审批证据必须同时成立。
	return validPolicyIdentity(row, q) && allowedPolicyUse(row.Action, row.Fields) &&
		validPolicyTime(row, q) && validPolicyScope(row, q) && validPolicyApproval(row, q) &&
		row.TenantID == q.TenantID && row.BookID == q.BookID && row.Action == q.Action &&
		sameFieldSet(row.Fields, q.Fields)
}

// validPolicyIdentity 拒绝缺失的企业和账套标识。
func validPolicyIdentity(row orgPolicy, q policyQuery) bool {
	return row.TenantID != 0 && q.TenantID != 0 && row.BookID > 0 && q.BookID > 0
}

// validPolicyApproval 校验核准要素完整且审批人与操作人分离。
func validPolicyApproval(row orgPolicy, q policyQuery) bool {
	// 人员键不接受空白填充，证据和版本也不可为空。
	if !validPolicyText(row.Approver) || !validPolicyText(q.Actor) || !validPolicyText(row.Evidence) || !validPolicyText(row.Version) {
		return false
	}
	return row.Approver != q.Actor
}

// validPolicyText 拒绝空文本、纯空白及带首尾空白的人员键或版本。
func validPolicyText(value string) bool {
	return value != "" && strings.TrimSpace(value) == value
}

// validPolicyScope 校验策略根是查询目标本体或其明确祖先。
func validPolicyScope(row orgPolicy, q policyQuery) bool {
	// 空路径和零根节点均无法界定范围。
	if row.RootID == 0 || !validPolicyPath(q.Path) {
		return false
	}
	// 路径末位是更新目标或新增父节点，祖先范围必须显式包含下级。
	for i, id := range q.Path {
		if id == row.RootID {
			return row.Children || i == len(q.Path)-1
		}
	}
	return false
}

// validPolicyPath 校验根到目标的路径非空且节点唯一、编号有效。
func validPolicyPath(path []uint32) bool {
	// 空路径不能定位目标。
	if len(path) == 0 {
		return false
	}
	seen := map[uint32]bool{}
	// 零编号和重复节点都不是合法树路径。
	for _, id := range path {
		if id == 0 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// validPolicyTime 校验明确时刻落在完整有效的半开区间内。
func validPolicyTime(row orgPolicy, q policyQuery) bool {
	// 零时刻、倒置区间及相等端点都不是有效配置。
	if q.At.IsZero() || row.From.IsZero() || row.Until.IsZero() || !row.From.Before(row.Until) {
		return false
	}
	// Before 使用绝对时刻，天然统一不同时区。
	return !q.At.Before(row.From) && q.At.Before(row.Until)
}

// allowedPolicyUse 限定普通新增和两种单字段更新。
func allowedPolicyUse(action string, fields []string) bool {
	// 新增普通部门只能提交名称和编码。
	if action == "CREATE" {
		return sameFieldSet(fields, []string{"name", "code"})
	}
	// 更新只能单独更名或变更负责人。
	if action == "UPDATE" {
		return sameFieldSet(fields, []string{"name"}) || sameFieldSet(fields, []string{"leaderId"})
	}
	return false
}

// sameFieldSet 比较无重复字段的集合，字段顺序不影响结果。
func sameFieldSet(got, want []string) bool {
	// 长度不同或存在重复字段时直接拒绝。
	if len(got) != len(want) {
		return false
	}
	seen := map[string]bool{}
	for _, field := range got {
		if seen[field] {
			return false
		}
		seen[field] = true
	}
	// 每个必需字段都必须实际出现。
	for _, field := range want {
		if !seen[field] {
			return false
		}
	}
	return true
}
