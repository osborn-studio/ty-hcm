// 初始管理账套测试使用独立内存库和平台真实模型，不依赖其他业务包。
package adminseed

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// expect 核验错误类型。
func expect(t *testing.T, err, want error) {
	t.Helper()
	// 逐项比对预期业务错误。
	if !errors.Is(err, want) {
		t.Fatalf("得到 %v，预期 %v", err, want)
	}
}

// sysContext 模拟外层受控流程提供的系统视图。
func sysContext(t *testing.T) context.Context {
	t.Helper()
	return viewer.NewSystemViewerContext(t.Context())
}

// fixture 是受控初始账号的前置数据，均由外层流程事先建立，不含任何账套。
type fixture struct {
	client *ent.Client     // 单连接内存库
	tenant *ent.Tenant     // 已启用企业
	user   *ent.User       // 正常账号
	member *ent.Membership // 有效成员
	role   *ent.Role       // 受保护的 platform:admin 预设
}

// newFixture 为每个用例建立独立内存库和一组受控初始账号。
func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	expect(t, err, nil)
	// 单连接避免不同连接看到不同数据。
	db.SetMaxOpenConns(1)
	opt := enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	client := enttest.NewClient(t, opt)
	t.Cleanup(func() { expect(t, client.Close(), nil) })
	return prepare(t, client)
}

// prepare 在同一库内写入企业、账号、成员和控制行，再挂接管理员预设。
func prepare(t *testing.T, c *ent.Client) *fixture {
	t.Helper()
	ctx := sysContext(t)
	f := &fixture{client: c}
	f.tenant = c.Tenant.Create().SetCode(rand.Text()).SetName(rand.Text()).SetStatus("ON").SaveX(ctx)
	f.user = c.User.Create().SetTenantID(f.tenant.ID).SetUsername(rand.Text()).SetStatus("NORMAL").SaveX(ctx)
	f.member = c.Membership.Create().SetTenantID(f.tenant.ID).SetUserID(f.user.ID).SetIsPrimary(true).SetStatus("ACTIVE").SaveX(ctx)
	// 账号失效版本和企业配置控制行由外层初始化事先建立。
	c.HcmAccountEpoch.Create().SetID(int64(f.user.ID)).SaveX(ctx)
	c.HcmTenantGuard.Create().SetID(int64(f.tenant.ID)).SaveX(ctx)
	f.role = adminPreset(t, c, f)
	return f
}

// adminPreset 建立本企业受保护、启用、PRESET 的 platform:admin，并把成员的关系绑定到该角色。
func adminPreset(t *testing.T, c *ent.Client, f *fixture) *ent.Role {
	t.Helper()
	ctx := sysContext(t)
	r := c.Role.Create().SetTenantID(f.tenant.ID).SetCode("platform:admin").SetName("系统管理员").
		SetType(role.TypeTenant).SetIsProtected(true).SetStatus(role.StatusOn).SaveX(ctx)
	c.HcmRoleProfile.Create().SetID(int64(r.ID)).SetTenantID(int64(f.tenant.ID)).SetNameKey("系统管理员").
		SetKind("PRESET").SetState("ENABLED").SaveX(ctx)
	c.MembershipRole.Create().SetTenantID(f.tenant.ID).SetRoleID(r.ID).SetMembershipID(f.member.ID).
		SetIsPrimary(true).SetStatus(membershiprole.StatusActive).SaveX(ctx)
	return r
}

// input 生成显式指定编号、名称、时区、批准依据和起止时刻的初始化输入。
// 终点取自然日零点，用于区分“终点不含”与“终点当天整日计入”两种实现。
func (f *fixture) input() Input {
	from := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	until := time.Date(2027, 12, 18, 0, 0, 0, 0, time.UTC)
	return Input{TenantID: f.tenant.ID, UserID: f.user.ID, MembershipID: f.member.ID, RoleID: f.role.ID,
		Code: "BOOK" + rand.Text(), Name: "合成账套" + rand.Text()[:6], TimeZone: "UTC",
		Evidence: "合成验收：批准建立首个管理账套", From: from, Until: until}
}

// seed 模拟外层：在同一事务内调用 Create，失败或 keep 为假时回滚。
func (f *fixture) seed(t *testing.T, in Input, keep bool) (int64, error) {
	t.Helper()
	tx, err := f.client.Tx(sysContext(t))
	// 外层无法开启事务时用例不成立。
	if err != nil {
		t.Fatal(err)
	}
	id, err := Create(sysContext(t), tx, in)
	// 初始化失败不得提交。
	if err == nil && keep {
		err = tx.Commit()
	} else {
		expect(t, tx.Rollback(), nil)
	}
	return id, err
}

// seeded 是按新账套回读的全部管理数据。
type seeded struct {
	book       *ent.HcmBook        // 新账套
	grant      *ent.HcmGrant       // 管理授权
	assignment *ent.HcmAssignment  // 初始分配
	scope      *ent.HcmMemberScope // 成员管理范围
}

// load 提交后回读账套及其唯一的授权、分配和成员范围。
func (f *fixture) load(t *testing.T, bookID int64) seeded {
	t.Helper()
	ctx := sysContext(t)
	var s seeded
	var err error
	// 每类必须恰好一行，多出的行会在 Only 处失败。
	s.book, err = f.client.HcmBook.Get(ctx, bookID)
	expect(t, err, nil)
	s.grant, err = f.client.HcmGrant.Query().Where(hcmgrant.BookID(bookID)).Only(ctx)
	expect(t, err, nil)
	s.assignment, err = f.client.HcmAssignment.Query().Where(hcmassignment.BookID(bookID)).Only(ctx)
	expect(t, err, nil)
	s.scope, err = f.client.HcmMemberScope.Query().Where(hcmmemberscope.BookID(bookID)).Only(ctx)
	expect(t, err, nil)
	return s
}

// residue 统计初始化可能写入的各表行数，用于确认回滚后无残留。
func (f *fixture) residue(t *testing.T) map[string]int {
	t.Helper()
	ctx := sysContext(t)
	return map[string]int{
		"book":       f.client.HcmBook.Query().CountX(ctx),
		"grant":      f.client.HcmGrant.Query().CountX(ctx),
		"assignment": f.client.HcmAssignment.Query().CountX(ctx),
		"scope":      f.client.HcmMemberScope.Query().CountX(ctx),
		"event":      f.client.HcmEvent.Query().CountX(ctx),
		"permission": f.client.Permission.Query().Where(permission.Code("hcm:platform:manage")).CountX(ctx),
		"menu":       f.client.Menu.Query().Where(menu.Name("Hcm")).CountX(ctx),
		"link":       f.client.PermissionMenu.Query().CountX(ctx),
		"rolePerm":   f.client.RolePermission.Query().CountX(ctx),
	}
}

// expectEmpty 断言回滚后没有任何初始化残留。
func expectEmpty(t *testing.T, got map[string]int) {
	t.Helper()
	// 逐表核对为零。
	for name, n := range got {
		// 任意残留都说明写入逃逸出外层事务。
		if n != 0 {
			t.Fatalf("%s 残留 %d 行", name, n)
		}
	}
}

// decode 解析授权或审计中的 JSON 条件。
func decode(t *testing.T, raw []byte, v any) {
	t.Helper()
	// 条件必须是合法 JSON。
	expect(t, json.Unmarshal(raw, v), nil)
}

// scopeKey 返回账套标识的十进制字符串，即管理范围的稳定键。
func scopeKey(s seeded) string {
	return strconv.FormatInt(s.book.ID, 10)
}

// expectDay 断言日期列等于预期日历日，并以 UTC 零点存储，不携带任何时区偏移。
func expectDay(t *testing.T, got time.Time, want string) {
	t.Helper()
	// 日期列不随时区平移，统一为 UTC 零点。
	day, err := time.Parse(time.DateOnly, want)
	expect(t, err, nil)
	if !got.Equal(day) || got.Format(time.DateOnly) != want {
		t.Fatalf("得到 %s，预期 UTC 零点 %s", got.Format(time.RFC3339Nano), day.Format(time.RFC3339Nano))
	}
}
