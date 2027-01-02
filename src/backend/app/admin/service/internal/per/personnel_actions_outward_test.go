// 授权检查使用的对外动作名须列入名单，列入名单不等于已经授权。
package per

import (
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/policy"
)

// outwardActions 授权检查早已使用、原名单漏掉的动作。
func outwardActions() []string {
	return []string{"relation_change", "pay_approve", "phone_edit", "identity_edit", "card_edit", "card_check"}
}

// TestPERCatalogOutwardNames 漏掉的动作全部列入，且每次取得的次序相同、没有重复。
func TestPERCatalogOutwardNames(t *testing.T) {
	names := PersonnelActionNames()
	// 排序和去重沿用原有核对方式。
	index := actionIndex(t, names)
	for _, action := range outwardActions() {
		if !index[action] {
			t.Errorf("名单缺少授权动作：%s", action)
		}
	}
	if !slices.Equal(names, PersonnelActionNames()) {
		t.Fatal("两次取得的动作次序不同")
	}
}

// outwardGrant 组成一份范围、期限和字段都齐全的名册授权，只替换动作名。
func outwardGrant(action string) (policy.Request, policy.Grant) {
	at := time.Date(2028, 3, 12, 9, 0, 0, 0, time.UTC)
	q := policy.Request{Tenant: 1, Book: 2, Member: 3, At: at, Date: "2028-03-12", Action: action, Actor: "actor", Objects: []string{"a"}}
	// 授权覆盖同一门店和同一业务日。
	g := policy.Grant{Tenant: 1, Book: 2, Member: 3, From: at, Until: at.Add(time.Hour), First: "2028-03-01", Last: "2028-03-31",
		Enabled: true, Menu: personnelMenu, Action: action, State: []string{"STATELESS"}, Ceiling: q.Objects, Objects: q.Objects,
		Fields: map[string][]string{"staffNo": {"read"}, "name": {"masked"}}}
	return q, g
}

// TestPERCatalogOutwardNoGrant 新列入的名称没有进入判定表，即使授权齐全也不会直接放行。
func TestPERCatalogOutwardNoGrant(t *testing.T) {
	// 先确认对照授权有效，避免因样本残缺而全部拒绝。
	q, g := outwardGrant("roster")
	if !Allows(q, []policy.Grant{g}) {
		t.Fatal("对照授权本身无效")
	}
	for _, action := range outwardActions() {
		_, field := fieldSteps[action]
		_, catalog := catalogSpecs[action]
		q, g = outwardGrant(action)
		// 两张判定表和实际判定都不得认识新名称。
		if field || catalog || Allows(q, []policy.Grant{g}) {
			t.Errorf("列入名单后多出了可用权限：%s", action)
		}
	}
}
