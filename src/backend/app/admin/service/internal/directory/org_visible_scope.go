// 非管理账号只使用目录查询的明确范围，流程能力不产生目录授权。
package directory

import (
	"context"
	"strconv"

	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// permitted 企业管理员保留当日历史视图，其余主体按映射和实际授权交集查看。
func (q *orgReader) permitted(ctx context.Context, view map[uint32]orgperiod.Node) (map[uint32]bool, error) {
	if q.scope.shared && q.actor.Admin {
		allowed := map[uint32]bool{}
		for id := range view {
			allowed[id] = true
		}
		return allowed, nil
	}
	tr, err := orgLoad(ctx, q.db, q.actor.TenantID)
	// 账套范围与个人授权同时约束展示，管理员只看账套范围。
	scope := q.scope
	if err == nil && !q.actor.Admin {
		scope.own, err = q.directoryGrants(ctx, view)
	}
	if err != nil {
		return nil, err
	}
	return scope.sees(tr), nil
}

// directoryGrants 只认有效业务目录中的组织读取事项和本人当前账套。
func (q *orgReader) directoryGrants(ctx context.Context, view map[uint32]orgperiod.Node) (map[uint32]bool, error) {
	a := q.actor
	cat, err := scopecatalog.Load(a.TenantID, a.BookID)
	if err != nil {
		return nil, err
	}
	actions := map[string]string{}
	for _, it := range cat.Items {
		if it.Resource == "organization" {
			actions[it.ID] = it.Action
		}
	}
	k := scopeproof.Key{TenantID: a.TenantID, BookID: a.BookID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, At: q.now, Choice: a.Choice}
	rows, err := scopeproof.Current(ctx, q.db, k)
	if err != nil {
		return nil, err
	}
	return visibleGrants(view, rows, actions), nil
}

// visibleGrants 按叶级对象核验，不因某一部门获权而递归放大到所有下级。还没有登记组织版本时 view 为空值。
func visibleGrants(view map[uint32]orgperiod.Node, rows []scopeproof.Row, actions map[string]string) map[uint32]bool {
	allowed := map[uint32]bool{}
	for _, r := range rows {
		action := actions[r.ItemID]
		if action != "read" && action != "view" {
			continue
		}
		id, err := strconv.ParseUint(r.Key, 10, 32)
		if err != nil {
			continue
		}
		// 有版本时核对当期节点，没有版本时只认编号和组织类型。
		object := scopecatalog.Object{Kind: r.Kind, Key: r.Key, Group: r.Group}
		if workScope(object, view[uint32(id)]) || view == nil && plainScope(object, uint32(id)) {
			allowed[uint32(id)] = true
		}
	}
	return allowed
}
