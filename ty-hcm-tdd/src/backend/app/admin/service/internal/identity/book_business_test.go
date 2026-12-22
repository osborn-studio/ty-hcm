// 管理资格与业务办理资格分别形成当前会话的候选账套。
package identity

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/scopeitem"
	"go-wind-admin/app/admin/service/internal/scopelimit"
)

// TestBookMixed 明确验证管理甲账套，业务仅可办理乙账套。
func TestBookMixed(t *testing.T) {
	f := selectFixture(t)
	first := f.db.HcmBook.Query().OnlyIDX(f.ctx)
	second := f.business(t)
	login := f.login(t)
	a := f.bookActor(t, login)
	if a.BookID != 0 || a.Admin || len(a.Books) != 2 {
		t.Fatal("管理和业务未正确合并为两个候选")
	}
	admin, err := f.manager.SelectBook(f.ctx, login.Access, first)
	expect(t, err, nil)
	f.allowed(t, admin, true, "platform:admin")
	// 切入业务账套不能继承其他账套的管理资格。
	user, err := f.manager.SelectBook(f.ctx, admin.Access, second)
	expect(t, err, nil)
	f.allowed(t, user, false, "hcm:staff")
	if f.bookActor(t, user).BookID != second {
		t.Fatal("业务账套选择未生效")
	}
}

// TestBookBusinessUnavailable 不得在业务目录暂不可用时静默选择管理账套。
func TestBookBusinessUnavailable(t *testing.T) {
	f := selectFixture(t)
	f.business(t)
	token := f.login(t)
	file := os.Getenv("PLAT_SCOPE_CATALOG_FILE")
	expect(t, os.WriteFile(file, []byte("["), 0600), nil)
	_, err := f.manager.Resolve(f.ctx, token.Access)
	expect(t, err, ErrBookUnavailable)
}

// business 为当前账号创建有明确绑定、角色上限和一个门店的业务分配。
func (f fixture) business(t *testing.T) int64 {
	t.Helper()
	at := time.Now().UTC().Add(-24 * time.Hour)
	bound := f.db.HcmPersonBinding.Create().SetUserID(int64(f.userID)).SetBoundAt(at).SetPersonKey("p1").SetEvidenceRef("v1").SaveX(f.ctx)
	f.db.HcmAssignment.Update().SetBindingID(bound.ID).ExecX(f.ctx)
	book := f.db.HcmBook.Create().SetTenantID(int64(f.tenantID)).SetStatus("ENABLED").SetCode("B").SetName("乙账套").SetTimeZone("Asia/Shanghai").SaveX(f.ctx)
	role := int64(f.grant("hcm:staff", "CUSTOM", false))
	// 相同成员的两个分配绑定同一核准关联。
	row := f.db.HcmAssignment.Create().SetTenantID(book.TenantID).SetBookID(book.ID).SetMembershipID(int64(f.memberID)).
		SetRoleID(role).SetBindingID(bound.ID).SetAssignedBy(1).SetValidFrom(at).SetValidUntil(at.AddDate(0, 0, 7)).SetReason("合成验收").SaveX(f.ctx)
	in := scopelimit.Input{TenantID: book.TenantID, BookID: book.ID, RoleID: role, At: at, Until: row.ValidUntil, Reason: "合成数据"}
	grant := f.businessGrant(t, in)
	f.db.HcmMemberScope.Create().SetTenantID(book.TenantID).SetBookID(book.ID).SetAssignmentID(row.ID).SetRoleID(role).SetGrantID(grant).
		SetValidFrom(at).SetValidUntil(row.ValidUntil).SetDateFrom(at).SetDateTo(row.ValidUntil).SetReason("测试范围").
		SetScopeKind("STORE").SetScopeKey("st1").SetSourceVersion("v1").ExecX(f.ctx)
	return book.ID
}

// businessGrant 与正式目录共用事项和上限验证。
func (f fixture) businessGrant(t *testing.T, in scopelimit.Input) int64 {
	t.Helper()
	f.businessCatalog(t, in.BookID)
	tx, err := f.db.Tx(f.ctx)
	expect(t, err, nil)
	defer cleanup.Finish(tx.Rollback)
	item := scopeitem.Item{Name: "查询排班", Resource: "schedule", Action: "view"}
	link, err := scopeitem.Ensure(f.ctx, tx, item)
	expect(t, err, nil)
	// 目录投影必须与成员分配的权限点匹配。
	in.PermissionID, in.MenuID = link.PermissionID, link.MenuID
	in.Resource, in.Action = item.Resource, item.Action
	in.Objects = []scopelimit.Object{{Kind: "STORE", Key: "st1", Source: "v1"}}
	id, err := scopelimit.Apply(f.ctx, tx, in)
	expect(t, err, nil)
	expect(t, tx.Commit(), nil)
	return id
}

// businessCatalog 仅当前用例的核准业务目录。
func (f fixture) businessCatalog(t *testing.T, book int64) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "catalog.json")
	payload := fmt.Sprintf(`[{"tenantId":%d,"bookId":"%d","version":"v1","managers":[{"userId":7,"personKey":"m7"}],
"items":[{"id":"see","name":"查询排班","resource":"schedule","action":"view","objects":[
{"id":"east","name":"东店","kind":"STORE","key":"st1"}]}]}]`, f.tenantID, book)
	expect(t, os.WriteFile(file, []byte(payload), 0600), nil)
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", file)
}
