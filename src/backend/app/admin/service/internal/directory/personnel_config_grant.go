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
	if g.Action != per.ConfigLoad && g.Action != per.ConfigConfirm {
		return false
	}
	q.Action, q.Actor, q.Maker = g.Action, g.Actor, g.Maker
	// 一种动作只能在目录中出现一次。
	for _, it := range personnelItems(r.cat) {
		if it.Action != g.Action {
			continue
		}
		q.Objects = configObjects(it, g.Units)
		if len(q.Objects) != len(g.Units) {
			return false
		}
		return r.configSource(q, it)
	}
	return false
}

// configObjects 组织按实际数值稳定键匹配目录对象，工资组不能代表整个门店。
func configObjects(it scopecatalog.Item, units []int64) []string {
	ids := map[string]string{}
	for _, o := range it.Objects {
		if o.Kind != "STORE" || o.Group != "" {
			continue
		}
		if ids[o.Key] != "" {
			return nil
		}
		ids[o.Key] = o.ID
	}
	// 一个对象缺失就停，不能用剩余子集申请。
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
	sources := map[[4]int64]map[string]bool{}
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
		// 分别核过每个叶子的上限、期间及用途，再按同一原件核对整份覆盖。
		key := [4]int64{v.DirectID, v.RoleID, v.GrantID, v.AssignmentID}
		if sources[key] == nil {
			sources[key] = map[string]bool{}
		}
		sources[key][v.ObjectID] = true
	}
	for _, v := range sources {
		if len(v) == len(q.Objects) {
			return true
		}
	}
	return false
}

// configLeaf 授权判定沿用当前角色目录，动作对应的状态和核对节点由 per 统一给出。
func configLeaf(q policy.Request, it scopecatalog.Item, v scopeproof.Row) bool {
	direct := v.DirectID > 0 && v.RoleID == 0 && v.GrantID == 0 && v.AssignmentID == 0
	assigned := v.DirectID == 0 && v.RoleID > 0 && v.GrantID > 0 && v.AssignmentID > 0
	if !direct && !assigned || v.Kind != "STORE" || v.Group != "" || v.BookID != q.Book {
		return false
	}
	// 叶子要与本次目录内容一致。逐叶资格只用作同一原件覆盖检查的输入。
	for _, o := range it.Objects {
		if o.ID == v.ObjectID && o.Key == v.Key && o.Kind == v.Kind && o.Group == v.Group {
			return personnelAllowed(q, it, v)
		}
	}
	return false
}
