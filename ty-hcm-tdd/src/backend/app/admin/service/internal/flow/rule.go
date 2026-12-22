// Package flow 负责固定表单审批的纯业务判定。调用方提供事务内可信快照并持久化结果。
package flow

import (
	"strings"
	"time"
	"unicode/utf8"
)

// BizException 只携带可公开的业务原因。服务边界负责错误映射及受控日志。
type BizException string

// Error 返回稳定原因，不携带请求明细。
func (e BizException) Error() string { return string(e) }

const (
	// ErrInvalid 表示规则或输入不完整。
	ErrInvalid BizException = "FLOW_INVALID"
	// ErrConflict 表示相同范围时段冲突或依据已变化。
	ErrConflict BizException = "FLOW_CONFLICT"
)

// Node 是固定表单的一个节点，位置按切片索引加一确定。
type Node struct {
	Code      string // 唯一节点标识。
	Mode      string // ROLE、MANAGER 或 PERSON。
	RoleID    uint32 // 当前企业内的有效角色标识。
	PersonKey string // 指定自然人稳定键。
	Action    string // 要求的流程权限。
}

// Rule 描述一份待发布的固定规则。组织及角色归属由仓储同事务批量核实。
type Rule struct {
	TenantID     uint32    // 企业。
	BookID       int64     // 账套。
	CompanyKey   string    // 法人。
	BusinessCode string    // 业务类型。
	FormKey      string    // 固定表单。
	Scope        []string  // 同一组织版本下已展开的范围标识。
	Start        time.Time // 包含起点。
	End          time.Time // 不含终点。
	Nodes        []Node    // 有序固定节点。
}

// present 严格限制非空稳定键长度，拒绝前后空白。
func present(value string, limit int) bool {
	return value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit
}

// validNode 检查每种解析方式仅携带所需目标。
func validNode(n Node) bool {
	// 节点必须指定动作和编号。
	if !present(n.Code, 64) || !present(n.Action, 64) {
		return false
	}
	// 各解析方式互斥。
	switch n.Mode {
	case "ROLE":
		return n.RoleID > 0 && n.PersonKey == ""
	case "MANAGER":
		return n.RoleID == 0 && n.PersonKey == ""
	case "PERSON":
		return n.RoleID == 0 && present(n.PersonKey, 64)
	}
	return false
}

// validRule 检查固定规则及各节点，不读取外部状态。
func validRule(r Rule) bool {
	// 各项标识和有效期必须齐全。
	if r.TenantID == 0 || r.BookID <= 0 || !present(r.CompanyKey, 64) || !present(r.BusinessCode, 64) || !present(r.FormKey, 64) {
		return false
	}
	// 不允许空范围、空节点或空时段。
	if r.Start.IsZero() || !r.Start.Before(r.End) || len(r.Scope) == 0 || len(r.Nodes) == 0 {
		return false
	}
	return uniqueNodes(r.Nodes)
}

// uniqueNodes 检查节点是否有效且不重名。
func uniqueNodes(nodes []Node) bool {
	// 同一规则的节点编号不得重复。
	seen := map[string]bool{}
	// 按既定顺序逐个校验。
	for _, n := range nodes {
		// 拒绝解析不明的节点。
		if seen[n.Code] || !validNode(n) {
			return false
		}
		seen[n.Code] = true
	}
	return true
}

// overlaps 仅在同一业务上下文判断左闭右开的区间交叠。
func overlaps(a, b Rule) bool {
	return a.TenantID == b.TenantID && a.BookID == b.BookID && a.CompanyKey == b.CompanyKey &&
		a.BusinessCode == b.BusinessCode && a.FormKey == b.FormKey && a.Start.Before(b.End) && b.Start.Before(a.End)
}

// CheckRule 校验新版本和已有版本，调用者在企业配置锁内传入同一组织版本的范围。
func CheckRule(rule Rule, published []Rule) error {
	// 先检查表单和无歧义的门店集合。
	if !validRule(rule) {
		return ErrInvalid
	}
	scope, err := expanded(rule.Scope)
	// 无效范围不参与判交。
	if err != nil {
		return err
	}
	// 比较已发布版本。
	for _, old := range published {
		// 同一时段与同一实际覆盖范围不能重复生效。
		if overlaps(rule, old) && intersects(scope, old.Scope) {
			return ErrConflict
		}
	}
	return nil
}

// expanded 建立展开后的范围索引。
func expanded(keys []string) (map[string]bool, error) {
	scope := map[string]bool{}
	// 校验同一覆盖对象不会重复出现。
	for _, id := range keys {
		// 空或重复的范围不可发布。
		if !present(id, 64) || scope[id] {
			return nil, ErrInvalid
		}
		scope[id] = true
	}
	return scope, nil
}

// intersects 判交时父子范围已经按同一组织版本展开。
func intersects(scope map[string]bool, keys []string) bool {
	// 任一叶子相同即构成重叠。
	for _, id := range keys {
		// 不必继续检查其他门店。
		if scope[id] {
			return true
		}
	}
	return false
}
