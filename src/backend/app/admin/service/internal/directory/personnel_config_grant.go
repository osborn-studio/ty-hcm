// 配置按目录实际叶子核权，管理人、规则准备人和确认人没有默认互授关系。
package directory

import (
	"slices"
	"strconv"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// canConfigure 企业、选账和人员由锁内会话给出，目录只使用同一授予的全部对象。
func (r personnelRead) canConfigure(g perstore.PolicyGrant) bool {
	q := r.q
	if q.Tenant != g.Tenant || q.Book != g.Book || !slices.Equal(g.Books, []int64{q.Book}) || len(g.Units) == 0 {
		return false
	}
	if !slices.Contains([]string{per.ConfigLoad, per.ConfigConfirm}, g.Action) {
		return false
	}
	q.Action, q.Actor, q.Maker = g.Action, g.Actor, g.Maker
	// 一种动作只能在目录中出现一次。
	for _, it := range personnelItems(r.cat) {
		if it.Action != g.Action {
			continue
		}
		q.Objects = configObjects(it, g.Units)
		return len(q.Objects) == len(g.Units) && r.configSource(q, it)
	}
	return false
}

// configObjects 组织按实际数值稳定键匹配目录对象，工资组不能代表整个门店。
func configObjects(it scopecatalog.Item, units []int64) []string {
	ids := map[string]string{}
	for _, o := range it.Objects {
		if o.Kind == "STORE" && o.Group == "" {
			if ids[o.Key] != "" {
				return nil
			}
			ids[o.Key] = o.ID
		}
	}
	return configUnits(ids, units)
}

// configUnits 一个对象缺失就停，不能用剩余子集申请。
func configUnits(ids map[string]string, units []int64) []string {
	out := make([]string, 0, len(units))
	for _, id := range units {
		v := ids[strconv.FormatInt(id, 10)]
		if v == "" || slices.Contains(out, v) {
			return nil
		}
		out = append(out, v)
	}
	return out
}

// configSource 角色修订和分配缺一不可。直授使用独立原件，不能与任何角色合并。
func (r personnelRead) configSource(q policy.Request, it scopecatalog.Item) bool {
	grants := map[[4]int64]policy.Grant{}
	for _, v := range r.proof.Rows {
		if v.ItemID != it.ID || !slices.Contains(q.Objects, v.ObjectID) {
			continue
		}
		if r.proof.Denied(r.cat, it.ID, v.ObjectID) {
			return false
		}
		if !configLeaf(q, it, v) {
			continue
		}
		// 四列同时相同才属于同一来源，取各叶子有效期交集。
		key := [4]int64{v.DirectID, v.RoleID, v.GrantID, v.AssignmentID}
		grants[key] = extendConfigGrant(grants[key], q, it, v)
	}
	return configAllowed(q, grants)
}

// configAllowed 一份授予须独立覆盖整笔动作。不得把不完整的几份授予相加。
func configAllowed(q policy.Request, grants map[[4]int64]policy.Grant) bool {
	for _, g := range grants {
		if per.Allows(q, []policy.Grant{g}) {
			return true
		}
	}
	return false
}

// extendConfigGrant 只合并同一分配的实际范围。单个叶子已经核实当前节点及业务日。
func extendConfigGrant(g policy.Grant, q policy.Request, it scopecatalog.Item, v scopeproof.Row) policy.Grant {
	if len(g.Objects) == 0 {
		p, err := scopecatalog.NormalizeProfile(it.Profile)
		if err != nil {
			return policy.Grant{}
		}
		g = policy.Grant{Tenant: q.Tenant, Book: q.Book, Member: q.Member, From: q.At, Until: v.Until, Enabled: true, First: v.First, Last: v.Last,
			Menu: it.Resource, Action: it.Action, Flow: p.Flow, Node: p.Node, State: p.States, Fields: p.Fields}
	}
	// 共同有效的窗口中，所有叶子都需完整覆盖。
	if v.Until.Before(g.Until) {
		g.Until = v.Until
	}
	g.First, g.Last = max(g.First, v.First), min(g.Last, v.Last)
	if !slices.Contains(g.Objects, v.ObjectID) {
		g.Objects = append(g.Objects, v.ObjectID)
	}
	g.Ceiling = g.Objects
	return g
}

// configLeaf 授权判定沿用当前角色目录，动作对应的状态和核对节点由 per 统一给出。
func configLeaf(q policy.Request, it scopecatalog.Item, v scopeproof.Row) bool {
	return configObjectMatches(q, it, v) && personnelAllowed(q, it, v)
}

// configAssignment 只接受完整的分配或独立直授，不允许混合来源。
func configAssignment(v scopeproof.Row) bool {
	direct := v.DirectID > 0 && v.RoleID == 0 && v.GrantID == 0 && v.AssignmentID == 0
	assigned := v.DirectID == 0 && v.RoleID > 0 && v.GrantID > 0 && v.AssignmentID > 0
	return direct || assigned
}

// configObjectMatches 目录展示与办理都只认当前账套的同一门店。
func configObjectMatches(q policy.Request, it scopecatalog.Item, v scopeproof.Row) bool {
	if !configAssignment(v) || v.Kind != "STORE" || v.Group != "" || v.BookID != q.Book {
		return false
	}
	// 叶子要与本次目录内容一致。逐叶资格只用作同一原件覆盖检查的输入。
	for _, o := range it.Objects {
		if o.ID == v.ObjectID && o.Key == v.Key && o.Kind == v.Kind && o.Group == v.Group {
			return true
		}
	}
	return false
}
