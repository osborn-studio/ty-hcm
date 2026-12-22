// 从真实平台目录关系和授权修订核对各事项的范围上限。
package scopeview

import (
	"go-wind-admin/app/admin/service/internal/cleanup"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopeitem"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// grant 给指定事项配置两店上限，顺序故意与目录相反。
func (f *fixture) grant(index int) *ent.HcmGrant {
	f.t.Helper()
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	item := f.q.Catalog.Items[index]
	link, err := scopeitem.Ensure(f.ctx, tx, scopeitem.Item{Resource: item.Resource, Action: item.Action, Name: item.Name})
	if err != nil {
		f.t.Fatal(err)
	}
	// 复用真正的上限写入与企业角色投影，读写相互校验。
	id, err := scopelimit.Apply(f.ctx, tx, f.input(index, link))
	if err != nil {
		f.t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		f.t.Fatal(err)
	}
	return f.db.HcmGrant.GetX(f.ctx, id)
}

// input 为同一角色、同一账套的单个业务动作准备核准上限。
func (f *fixture) input(index int, link scopeitem.Link) scopelimit.Input {
	item := f.q.Catalog.Items[index]
	return scopelimit.Input{TenantID: f.q.TenantID, BookID: f.q.BookID, RoleID: f.q.RoleID,
		PermissionID: link.PermissionID, MenuID: link.MenuID, Resource: item.Resource, Action: item.Action,
		Reason: "核准两店", At: f.q.At, Until: f.q.At.AddDate(1, 0, 0),
		Objects: []scopelimit.Object{{Kind: "STORE", Key: "s1", Source: "v1"}, {Kind: "STORE", Key: "s2", Group: "pay", Source: "v1"}}}
}

// TestScopeViewItem 目录顺序稳定，动作之间不共用同一份上限。
func TestScopeViewItem(t *testing.T) {
	f := setup(t)
	g := f.grant(0)
	v := f.read(0)
	item := v.Items[0]
	if item.GrantID != g.ID || !item.Usable || !item.Until.Equal(g.ValidUntil) || !slices.Equal(item.Limit, []string{"west", "east"}) {
		t.Fatal("有效修订与目录不匹配")
	}
	if v.Items[1].Usable || v.Items[1].GrantID != 0 || len(v.Items[1].Limit) != 0 {
		t.Fatal("另一事项不应继承上限")
	}
	// 歧义版本不得按顺序或角色名猜测。
	f.q.Catalog.Version = "v2"
	item = f.read(0).Items[0]
	if item.Usable || item.GrantID != g.ID || len(item.Limit) != 0 {
		t.Fatal("核准版本变化后仍沿用旧范围")
	}
}

// TestScopeViewProjection 任一角色投影、权限、菜单或关系被关闭均不可分配。
func TestScopeViewProjection(t *testing.T) {
	for name, change := range invalidProjections() {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.grant(0)
			change(f)
			if f.read(0).Items[0].Usable {
				t.Fatal("失效上限仍能用于成员分配")
			}
		})
	}
}

// invalidProjections 每项只改变一处原本有效的授权依据。
func invalidProjections() map[string]func(*fixture) {
	return map[string]func(*fixture){
		"角色投影": func(f *fixture) { f.db.RolePermission.Update().SetStatus("OFF").ExecX(f.ctx) },
		"权限目录": func(f *fixture) { f.db.Permission.Update().SetStatus("OFF").ExecX(f.ctx) },
		"业务菜单": func(f *fixture) { f.db.Menu.Update().SetStatus("OFF").ExecX(f.ctx) },
		"关联失效": func(f *fixture) { f.db.PermissionMenu.Update().SetDeletedAt(f.q.At).ExecX(f.ctx) },
		"上限菜单": func(f *fixture) { f.db.HcmGrant.Update().SetMenuEnabled(false).ExecX(f.ctx) },
		"授权拒绝": func(f *fixture) { f.db.HcmGrant.Update().SetEffect("DENY").ExecX(f.ctx) },
		"工资组": func(f *fixture) {
			f.q.Catalog.Items[0].Objects[0].Group = "new"
			f.q.Catalog.Items[0].Objects = f.q.Catalog.Items[0].Objects[:1]
		},
	}
}

// TestScopeViewPeriod 当前上限含起点，不含截止，预约撤销提前截断。
func TestScopeViewPeriod(t *testing.T) {
	f := setup(t)
	g := f.grant(0)
	cut := f.q.At.Add(time.Hour)
	f.db.HcmGrant.UpdateOne(g).SetRevokedAt(cut).ExecX(f.ctx)
	if !f.read(0).Items[0].Until.Equal(cut) {
		t.Fatal("未显示实际提前终止的时间")
	}
	f.q.At = cut
	if f.read(0).Items[0].GrantID != 0 {
		t.Fatal("复用了已经撤销的修订")
	}
}
