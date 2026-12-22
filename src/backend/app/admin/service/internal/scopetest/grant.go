// Package scopetest 只为包级测试提供已存在的管理权限前提，严禁用于服务初始化。
package scopetest

import (
	"context"
	"crypto/rand"
	"fmt"
	"strconv"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/pkg/entgo/viewer"
)

// Principal 是隔离库已建好的预设管理身份。
type Principal struct {
	Tenant uint32 // 企业
	User   uint32 // 账号
	Member uint32 // 企业成员
}

// Grant 只填入被测逻辑需要的事实，不调用生产授权判定。
func Grant(t *testing.T, db *ent.Client, who Principal) int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rid := db.Role.Query().Where(role.TenantID(who.Tenant), role.Code("platform:admin")).OnlyIDX(ctx)
	book := db.HcmBook.Create().SetTenantID(int64(who.Tenant)).SetCode(rand.Text()).
		SetName("独立测试账套").SetTimeZone("Asia/Shanghai").SetStatus("ENABLED").SaveX(ctx)
	// 授权提前一天开始，覆盖测试期间的自然日及即时请求。
	from := time.Now().UTC().Add(-24 * time.Hour)
	a := db.HcmAssignment.Create().SetTenantID(book.TenantID).SetBookID(book.ID).
		SetMembershipID(int64(who.Member)).SetAssignedBy(int64(who.User)).SetRoleID(int64(rid)).
		SetValidFrom(from).SetValidUntil(from.Add(72 * time.Hour)).SetReason("测试前提").SaveX(ctx)
	loc, err := time.LoadLocation(book.TimeZone)
	if err != nil {
		t.Fatal(err)
	}
	scope(ctx, db, a, loc)
	return book.ID
}

// directory 测试中不同企业共享同一菜单和权限目录。
func directory(ctx context.Context, db *ent.Client) (uint32, uint32) {
	const code = "hcm:platform:manage"
	// 仅当尚未建目录时填充权限菜单。
	if db.Permission.Query().Where(permission.Code(code)).ExistX(ctx) {
		return db.Permission.Query().Where(permission.Code(code)).OnlyIDX(ctx), db.Menu.Query().Where(menu.Name("Hcm")).OnlyIDX(ctx)
	}
	p := db.Permission.Create().SetCode(code).SetName("管理范围测试").SetStatus("ON").SaveX(ctx)
	m := db.Menu.Create().SetName("Hcm").SetPath("/hcm").SetStatus("ON").SaveX(ctx)
	db.PermissionMenu.Create().SetPermissionID(p.ID).SetMenuID(m.ID).ExecX(ctx)
	return p.ID, m.ID
}

// scope 只创建可管理本账套的单项授权，不增加角色或审计事件。
func scope(ctx context.Context, db *ent.Client, a *ent.HcmAssignment, loc *time.Location) {
	pid, mid := directory(ctx, db)
	// 多账套共用同一平台角色与权限关联。
	if !db.RolePermission.Query().Where(rolepermission.RoleID(uint32(a.RoleID)), rolepermission.PermissionID(pid)).ExistX(ctx) {
		db.RolePermission.Create().SetTenantID(uint32(a.TenantID)).SetRoleID(uint32(a.RoleID)).
			SetPermissionID(pid).SetStatus("ON").SetEffect("ALLOW").ExecX(ctx)
	}
	key := strconv.FormatInt(a.BookID, 10)
	// 角色上限和实际成员范围必须匹配同一个授权修订。
	g := db.HcmGrant.Create().SetTenantID(a.TenantID).SetBookID(a.BookID).SetRoleID(a.RoleID).
		SetPermissionID(int64(pid)).SetMenuID(int64(mid)).SetRuleKey("hcm:platform:manage").
		SetResourceCode("hcm.platform").SetActionCode("manage").SetMenuEnabled(true).SetEffect("ALLOW").
		SetCeiling([]byte(fmt.Sprintf(`[%q]`, key))).SetFieldPolicy([]byte("{}")).SetStateSet([]byte(`["ENABLED"]`)).
		SetValidFrom(a.ValidFrom).SetValidUntil(a.ValidUntil).SetReason(a.Reason).SaveX(ctx)
	start, end := BusinessDays(a.ValidFrom, a.ValidUntil, loc)
	db.HcmMemberScope.Create().SetTenantID(a.TenantID).SetBookID(a.BookID).SetRoleID(a.RoleID).
		SetAssignmentID(a.ID).SetGrantID(g.ID).SetScopeKind("BOOK").SetScopeKey(key).SetSourceVersion("1").
		SetValidFrom(a.ValidFrom).SetValidUntil(a.ValidUntil).SetDateFrom(start).SetDateTo(end).
		SetReason(a.Reason).ExecX(ctx)
}
