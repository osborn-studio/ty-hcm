// 管理授权读取器测试夹具。每个用例使用独立内存库与合成身份，不引用任何真实资料。
package adminscope_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// day 用例统一的时间步长。
const day = 24 * time.Hour

// at 是用例统一的核验时刻。
var at = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

// fixture 为单个用例提供独立内存库与合成身份。
type fixture struct {
	t      *testing.T  // 当前用例
	db     *sql.DB     // 内存库连接，仅用于模拟约束失效
	client *ent.Client // 统一客户端
	tenant uint32      // 合成企业
	user   uint32      // 合成账号
	member uint32      // 合成成员
	role   uint32      // 合成角色
	perm   uint32      // 真实权限目录标识
	menu   uint32      // 真实菜单目录标识
	at     time.Time   // 统一核验时刻
}

// span 授权时段：起点含、终点不含，撤销只缩短。
type span struct {
	from    time.Time  // 起始时刻，零值取核验时刻前一天
	until   time.Time  // 失效时刻，零值取核验时刻后一天
	revoked *time.Time // 撤销生效时刻，nil 表示未撤销
}

// chain 描述一条证据链的可调形态，零值即管理域的合法形态。
type chain struct {
	binding  *int64    // 分配固定的人员关联，nil 表示未绑定
	menuOff  bool      // 是否关闭入口
	effect   string    // 授权效果，零值为 ALLOW
	revision int32     // 授权修订号，零值为 1
	rule     string    // 授权规则编号
	resource string    // 授权资源
	action   string    // 授权动作
	ceiling  string    // 角色上限 JSON
	states   string    // 适用状态 JSON
	fields   string    // 字段用途 JSON
	flow     string    // 流程动作
	kind     string    // 成员范围类型
	key      string    // 成员范围键
	children bool      // 成员范围是否包含下级
	group    string    // 成员范围的工资组约束
	assign   span      // 分配时段
	grant    span      // 授权时段
	scope    span      // 成员范围时段
	from     time.Time // 成员范围首个业务日，零值不限制
	to       time.Time // 成员范围末个业务日，零值不限制
}

// evidence 保存已落库的完整证据链，供用例按需破坏其中一项。
type evidence struct {
	assignment *ent.HcmAssignment  // 成员角色分配
	grant      *ent.HcmGrant       // 授权修订
	scope      *ent.HcmMemberScope // 成员范围
}

// expect 核验错误类型。
func expect(t *testing.T, err, want error) {
	t.Helper()
	// 逐项比对预期错误。
	if !errors.Is(err, want) {
		t.Fatalf("得到 %v，预期 %v", err, want)
	}
}

// each 逐项运行表驱动用例：夹具由各项自行创建，互不影响。
func each[T any](t *testing.T, cases []T, label func(T) string, run func(*testing.T, T)) {
	t.Helper()
	// 按用例名逐项建立子用例。
	for _, c := range cases {
		t.Run(label(c), func(t *testing.T) { run(t, c) })
	}
}

// or 返回首选值，为空时取默认值。
func or(v, fallback string) string {
	// 空串表示未指定。
	if v == "" {
		return fallback
	}
	return v
}

// ptr 返回时刻的指针，便于表达撤销时刻。
func ptr(t time.Time) *time.Time { return &t }

// date 生成不带时区的自然日。
func date(year int, month time.Month, dom int) time.Time {
	return time.Date(year, month, dom, 0, 0, 0, 0, time.UTC)
}

// bookKey 返回账套标识的十进制字符串，即管理范围的稳定键。
func bookKey(id int64) string { return strconv.FormatInt(id, 10) }

// newStore 建立单连接内存库并在其上自动建表，避免不同连接得到不同数据。
func newStore(t *testing.T) (*sql.DB, *ent.Client) {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	expect(t, err, nil)
	db.SetMaxOpenConns(1)
	opt := enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	client := enttest.NewClient(t, opt)
	t.Cleanup(func() { expect(t, client.Close(), nil) })
	return db, client
}

// newFixture 建立平台身份、启用角色以及真实的权限和菜单目录。
func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, client := newStore(t)
	f := &fixture{t: t, db: db, client: client, at: at}
	ctx := viewer.NewSystemViewerContext(t.Context())
	org := f.client.Tenant.Create().SetCode(rand.Text()).SetName("合成企业").SetStatus("ON").SaveX(ctx)
	u := f.client.User.Create().SetTenantID(org.ID).SetUsername(rand.Text()).SetStatus("NORMAL").SaveX(ctx)
	m := f.client.Membership.Create().SetTenantID(org.ID).SetUserID(u.ID).SetIsPrimary(true).SetStatus("ACTIVE").SaveX(ctx)
	r := f.client.Role.Create().SetTenantID(org.ID).SetName("合成管理员").SetCode("hcm:custom:" + rand.Text()).
		SetType(role.TypeTenant).SetStatus(role.StatusOn).SaveX(ctx)
	f.client.HcmRoleProfile.Create().SetID(int64(r.ID)).SetTenantID(int64(org.ID)).
		SetNameKey("合成管理员").SetKind("CUSTOM").SetState("ENABLED").ExecX(ctx)
	p := f.client.Permission.Create().SetName("平台管理").SetCode("hcm:platform:manage").SaveX(ctx)
	n := f.client.Menu.Create().SetName("Hcm").SetPath("/hcm").SaveX(ctx)
	f.tenant, f.user, f.member, f.role, f.perm, f.menu = org.ID, u.ID, m.ID, r.ID, p.ID, n.ID
	// 管理授权应有的平台关联：权限与菜单关联，以及本企业当前角色对该权限 ON、ALLOW 的角色权限关联。
	f.linkMenu()
	f.linkRole(r.ID)
	return f
}

// linkMenu 写入权限与菜单之间的真实关联。
func (f *fixture) linkMenu() {
	f.client.PermissionMenu.Create().SetPermissionID(f.perm).SetMenuID(f.menu).ExecX(f.system())
}

// linkRole 写入本企业指定角色对该权限未删除、状态 ON、效果 ALLOW 的角色权限关联。
func (f *fixture) linkRole(role uint32) {
	f.linkRoleAs(f.tenant, role)
}

// linkRoleAs 在指定企业下写入同样的角色权限关联，用于构造挂错企业的关系。
func (f *fixture) linkRoleAs(tenant, role uint32) {
	f.client.RolePermission.Create().SetTenantID(tenant).SetRoleID(role).SetPermissionID(f.perm).
		SetStatus(rolepermission.StatusOn).SetEffect(rolepermission.EffectAllow).ExecX(f.system())
}

// system 返回系统视图上下文，仅用于写入合成数据。
func (f *fixture) system() context.Context {
	return viewer.NewSystemViewerContext(f.t.Context())
}

// view 返回成员视图上下文，与业务层调用读取器时的上下文一致。
func (f *fixture) view() context.Context {
	return viewer.WithMember(f.t.Context(), f.user, f.tenant)
}

// book 新建指定状态和时区的账套。
func (f *fixture) book(status, zone string) *ent.HcmBook {
	return f.client.HcmBook.Create().SetTenantID(int64(f.tenant)).SetCode(rand.Text()).SetName("合成账套").
		SetStatus(status).SetTimeZone(zone).SaveX(f.system())
}

// bindingAt 为账号写入一条自指定时刻开始的人员关联并返回其标识；ended 为 true 时表示已结束的历史关联。
func (f *fixture) bindingAt(boundAt time.Time, ended bool) int64 {
	row := f.client.HcmPersonBinding.Create().SetUserID(int64(f.user)).SetPersonKey(rand.Text()).
		SetBoundAt(boundAt).SetEvidenceRef("合成核验")
	// 历史关联在核验时刻之前已经结束。
	if ended {
		row.SetEndedAt(f.at.Add(-time.Hour))
	}
	return row.SaveX(f.system()).ID
}

// window 把零值时段展开为核验时刻前后各一天。
func (f *fixture) window(s span) (time.Time, time.Time) {
	// 未指定起始时刻时取核验时刻前一天。
	if s.from.IsZero() {
		s.from = f.at.Add(-day)
	}
	// 未指定失效时刻时取核验时刻后一天。
	if s.until.IsZero() {
		s.until = f.at.Add(day)
	}
	return s.from, s.until
}

// seed 按给定形态写入分配、授权和成员范围，返回三行记录。
func (f *fixture) seed(b *ent.HcmBook, c chain) evidence {
	e := evidence{}
	e.assignment = f.assignment(b, c)
	e.grant = f.grant(b, c)
	e.scope = f.memberScope(b, c, e)
	return e
}

// assignment 写入本成员在本账套以当前角色的分配。
func (f *fixture) assignment(b *ent.HcmBook, c chain) *ent.HcmAssignment {
	from, until := f.window(c.assign)
	return f.client.HcmAssignment.Create().SetTenantID(int64(f.tenant)).SetBookID(b.ID).
		SetMembershipID(int64(f.member)).SetRoleID(int64(f.role)).SetNillableBindingID(c.binding).
		SetAssignedBy(int64(f.user)).SetReason("合成分配").
		SetValidFrom(from).SetValidUntil(until).SetNillableRevokedAt(c.assign.revoked).
		SaveX(f.system())
}

// grant 写入管理规则的一条授权修订，形态按 chain 指定，默认上限只含本账套。
func (f *fixture) grant(b *ent.HcmBook, c chain) *ent.HcmGrant {
	from, until := f.window(c.grant)
	row := f.grantShape(b, c).SetReason("合成授权").
		SetValidFrom(from).SetValidUntil(until).SetNillableRevokedAt(c.grant.revoked)
	// 带流程动作的修订用于验证管理域不涉及流程。
	if c.flow != "" {
		row.SetFlowAction(c.flow)
	}
	return row.SaveX(f.system())
}

// grantShape 写入授权的企业、账套、角色、目录引用及各形态字段。
func (f *fixture) grantShape(b *ent.HcmBook, c chain) *ent.HcmGrantCreate {
	row := f.client.HcmGrant.Create().SetTenantID(int64(f.tenant)).SetBookID(b.ID).SetRoleID(int64(f.role)).
		SetRuleKey(or(c.rule, "hcm:platform:manage")).SetRevisionNo(revision(c.revision)).
		SetPermissionID(int64(f.perm)).SetMenuID(int64(f.menu)).SetMenuEnabled(!c.menuOff).
		SetEffect(or(c.effect, "ALLOW")).SetResourceCode(or(c.resource, "hcm.platform")).SetActionCode(or(c.action, "manage")).
		SetFieldPolicy([]byte(or(c.fields, `{}`))).SetStateSet([]byte(or(c.states, `["ENABLED"]`)))
	// 未指定上限时只含本账套。
	if c.ceiling == "" {
		return row.SetCeiling([]byte(fmt.Sprintf(`[%q]`, bookKey(b.ID))))
	}
	return row.SetCeiling([]byte(c.ceiling))
}

// revision 未指定修订号时使用首版。
func revision(v int32) int32 {
	// 零值表示首版。
	if v == 0 {
		return 1
	}
	return v
}

// memberScope 写入把分配和授权修订挂在同一账套上的管理范围，形态按 chain 指定。
func (f *fixture) memberScope(b *ent.HcmBook, c chain, e evidence) *ent.HcmMemberScope {
	from, until := f.window(c.scope)
	first, last := c.from, c.to
	// 未指定业务日时不限制日期。
	if first.IsZero() {
		first = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if last.IsZero() {
		last = time.Date(2999, 12, 31, 0, 0, 0, 0, time.UTC)
	}
	row := f.client.HcmMemberScope.Create().SetTenantID(int64(f.tenant)).SetBookID(b.ID).SetRoleID(int64(f.role)).
		SetAssignmentID(e.assignment.ID).SetGrantID(e.grant.ID).SetScopeKind(or(c.kind, "BOOK")).
		SetScopeKey(or(c.key, bookKey(b.ID))).SetIncludeChildren(c.children).
		SetSourceVersion("1").SetReason("合成范围").SetDateFrom(first).SetDateTo(last).
		SetValidFrom(from).SetValidUntil(until).SetNillableRevokedAt(c.scope.revoked)
	// 指定工资组时写入附加约束。
	if c.group != "" {
		row.SetGroupKey(c.group)
	}
	return row.SaveX(f.system())
}

// subject 返回本夹具身份对应的读取主体。
func (f *fixture) subject() adminscope.Subject {
	return adminscope.Subject{TenantID: f.tenant, UserID: f.user, MembershipID: f.member, RoleID: f.role}
}

// active 以成员视图上下文在核验时刻调用读取器。
func (f *fixture) active() ([]adminscope.Book, error) {
	return adminscope.Active(f.view(), f.client, f.subject(), f.at)
}

// allowed 返回唯一账套在核验时刻后一天结束时的预期结果。
func allowed(b *ent.HcmBook) []adminscope.Book {
	return []adminscope.Book{{ID: b.ID, Code: b.Code, Name: b.Name, Until: at.Add(day)}}
}

// sameBooks 逐项比较账套字段，结束时刻按绝对时间比较。
func sameBooks(got, want []adminscope.Book) bool {
	// 数量不同直接判为不一致。
	if len(got) != len(want) {
		return false
	}
	// 逐项核对标识、展示字段和结束时刻。
	for i := range want {
		if got[i].ID != want[i].ID || got[i].Code != want[i].Code || got[i].Name != want[i].Name || !got[i].Until.Equal(want[i].Until) {
			return false
		}
	}
	return true
}
