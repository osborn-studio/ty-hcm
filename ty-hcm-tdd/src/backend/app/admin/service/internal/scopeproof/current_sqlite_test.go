// 真实投影、角色上限、当前分配和已核准目录共同决定成员可见的范围。
package scopeproof

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/scopeitem"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// catalog 每次从测试专用文件重新读取最新核准版本。
func (f *fixture) catalog(version string) {
	f.t.Helper()
	name := filepath.Join(f.t.TempDir(), "scope.json")
	data := fmt.Sprintf(`[{"tenantId":%d,"bookId":"%d","version":"%s","managers":[{"userId":7,"personKey":"m7"}],
"items":[{"id":"see","name":"查询排班","resource":"schedule","action":"view","objects":[
{"id":"east","name":"东店","kind":"STORE","key":"st1","group":"w1"},
{"id":"west","name":"西店","kind":"STORE","key":"st2","group":"w2"},
{"id":"self","name":"本人","kind":"SELF","key":"SELF"}]}]}]`, f.key.TenantID, f.book, version)
	if err := os.WriteFile(name, []byte(data), 0600); err != nil {
		f.t.Fatal(err)
	}
	f.t.Setenv("PLAT_SCOPE_CATALOG_FILE", name)
}

// 0007-P 夹具说明：项目 Ent 客户端没有 TxX。按项目既有 Tx 签名检查创建失败，测试业务断言保持不变。
// grant 执行真实的角色上限设置。
func (f *fixture) grant(rid uint32) int64 {
	f.t.Helper()
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer cleanup.Finish(tx.Rollback)
	// 在同一事务内创建业务目录及角色上限。
	item := scopeitem.Item{Name: "查询排班", Resource: "schedule", Action: "view"}
	link, err := scopeitem.Ensure(f.ctx, tx, item)
	if err != nil {
		f.t.Fatal(err)
	}
	in := f.ceiling(rid, item, link)
	// 确认提交后，成员范围才能关联此修订。
	id, err := scopelimit.Apply(f.ctx, tx, in)
	if err != nil {
		f.t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// ceiling 创建可用于测试完整条件、门店和本人的角色上限。
func (f *fixture) ceiling(rid uint32, item scopeitem.Item, link scopeitem.Link) scopelimit.Input {
	return scopelimit.Input{TenantID: int64(f.key.TenantID), BookID: f.book, RoleID: int64(rid), PermissionID: link.PermissionID, MenuID: link.MenuID,
		Resource: item.Resource, Action: item.Action, Reason: "合成目录", At: f.key.At, Until: f.key.At.AddDate(0, 0, 5),
		Objects: []scopelimit.Object{{Kind: "STORE", Key: "st1", Group: "w1", Source: "v1"}, {Kind: "STORE", Key: "st2", Group: "w2", Source: "v1"},
			{Kind: "SELF", Key: "SELF", Source: "v1"}}}
}

// put 每条范围都挂在给定成员的分配与同一角色修订上。
func (f *fixture) put(a, g int64, rid uint32) *ent.HcmMemberScopeCreate {
	k := f.key
	return f.db.HcmMemberScope.Create().SetTenantID(int64(k.TenantID)).SetBookID(f.book).
		SetAssignmentID(a).SetRoleID(int64(rid)).SetGrantID(g).SetSourceVersion("v1").SetReason("店长范围").
		SetValidFrom(k.At).SetValidUntil(k.At.AddDate(0, 0, 6)).SetDateFrom(k.At).SetDateTo(k.At.AddDate(0, 0, 7))
}

// expect 每次都从存储端重新获取，不复用之前的结果。
func (f *fixture) expect(count int) []Row {
	f.t.Helper()
	rows, err := Current(f.t.Context(), f.db, f.key)
	if err != nil || len(rows) != count {
		f.t.Fatalf("期望%d项，得到%v，错误%v", count, rows, err)
	}
	return rows
}

// TestCurrent 角色上限不会自动授给任何成员。相同授权的单项成员范围按完整条件回读。
func TestCurrent(t *testing.T) {
	f := setup(t)
	f.catalog("v1")
	g := f.grant(f.role)
	f.expect(0)
	// 成员只有东店，不得看到上限中其他门店。
	f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st1").SetGroupKey("w1").ExecX(f.ctx)
	row := f.expect(1)[0]
	if row.BookID != f.book || row.RoleID != int64(f.role) || row.RoleName != "店长" || row.ItemID != "see" || row.ItemName != "查询排班" ||
		row.ObjectID != "east" || row.ObjectName != "东店" || row.Kind != "STORE" || row.Key != "st1" || row.Group != "w1" || !row.Until.Equal(f.key.At.Add(120*time.Hour)) {
		t.Fatal("当前事项与有效对象回读不一致", row)
	}
	// 核准版本切换时旧条件不应沿用。
	f.catalog("v2")
	f.expect(0)
}

// TestExactObject 不能拆开同一授权中的工资组与组织条件重新组合。
func TestExactObject(t *testing.T) {
	f := setup(t)
	f.catalog("v1")
	g := f.grant(f.role)
	f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st1").SetGroupKey("w2").ExecX(f.ctx)
	f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st2").ExecX(f.ctx)
	f.put(f.assignment, g, f.role).SetScopeKind("STORE").SetScopeKey("st1").SetGroupKey("w1").SetIncludeChildren(true).ExecX(f.ctx)
	f.expect(0)
	// 本人范围仍要求该账号的当前人员关联。
	f.put(f.assignment, g, f.role).SetScopeKind("SELF").SetScopeKey("SELF").ExecX(f.ctx)
	if f.expect(1)[0].ObjectID != "self" {
		t.Fatal("未独立核对本人关系")
	}
	f.db.HcmPersonBinding.Update().SetEndedAt(f.key.At).ExecX(f.ctx)
	f.expect(0)
}
