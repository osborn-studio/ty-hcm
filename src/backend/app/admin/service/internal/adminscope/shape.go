// 管理域固定形态：任何无法解析或偏离的结构都视为未知，不放权。
package adminscope

import (
	"encoding/json"
	"slices"
	"strconv"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// effectAllow、effectDeny 是授权效果的两个已定义取值，其余均为未知。
const (
	effectAllow = "ALLOW" // 允许
	effectDeny  = "DENY"  // 显式拒绝
)

// validGrant 授权修订须时段有效、引用真实目录、形态固定且上限含所在账套；允许还须开启入口。
func (r *reader) validGrant(g *ent.HcmGrant) bool {
	// 时段、目录引用、形态和上限缺一不可。
	if !live(g.ValidFrom, g.ValidUntil, g.RevokedAt, r.at) || !r.referenced(g) || !shaped(g) || !covers(g) {
		return false
	}
	// 显式拒绝不要求开启入口；允许必须开启入口；其他效果未知。
	return g.Effect == effectDeny || g.Effect == effectAllow && g.MenuEnabled
}

// referenced 授权引用的权限和菜单必须与真实目录一致。
func (r *reader) referenced(g *ent.HcmGrant) bool {
	return g.PermissionID == int64(r.permission) && g.MenuID == int64(r.menu)
}

// shaped 授权修订的形态固定：状态集恰为启用、字段策略为空对象且不涉及流程。
func shaped(g *ent.HcmGrant) bool {
	states, ok := stringList(g.StateSet)
	// 状态集须是只含启用的字符串数组。
	if !ok || !slices.Equal(states, []string{bookEnabled}) {
		return false
	}
	// 字段策略须为空对象，且不涉及任何流程动作或节点。
	return emptyObject(g.FieldPolicy) && g.FlowAction == nil && g.NodeCode == nil
}

// covers 上限是 JSON 字符串数组，且包含授权所在账套的十进制标识。
func covers(g *ent.HcmGrant) bool {
	ceiling, ok := stringList(g.Ceiling)
	// 无法解析的上限不得放权。
	return ok && slices.Contains(ceiling, bookKey(g.BookID))
}

// managed 成员范围必须恰好是所在账套本身：类型为账套、键为账套标识、不含下级、不带工资组。
func managed(sc *ent.HcmMemberScope) bool {
	return sc.ScopeKind == scopeKind && sc.ScopeKey == bookKey(sc.BookID) && !sc.IncludeChildren && sc.GroupKey == nil
}

// bookKey 返回账套标识的十进制字符串，即管理范围的稳定键。
func bookKey(id int64) string { return strconv.FormatInt(id, 10) }

// stringList 解析 JSON 字符串数组；不是数组、元素不是字符串或无法解析时返回 false。
func stringList(raw []byte) ([]string, bool) {
	var items []string
	// 类型不符或内容损坏都视为未知。
	if json.Unmarshal(raw, &items) != nil {
		return nil, false
	}
	return items, true
}

// emptyObject 判断 JSON 是否恰为空对象；空值、数组或含任意字段都不算。
func emptyObject(raw []byte) bool {
	var fields map[string]json.RawMessage
	// 解析失败或 JSON 空值得到的 nil 映射都不是空对象。
	return json.Unmarshal(raw, &fields) == nil && fields != nil && len(fields) == 0
}
