// 管理授权读取器验收测试：只凭同一账套上完整的分配、授权和成员范围放行。
package adminscope_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/data/ent/permissionmenu"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
)

// TestActiveAllowed 同一账套上完整的分配、授权和成员范围放行，结束时刻为三段共同的失效时刻。
func TestActiveAllowed(t *testing.T) {
	f := newFixture(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	f.seed(b, chain{})
	got, err := f.active()
	expect(t, err, nil)
	// 核对账套字段及结束时刻。
	want := []adminscope.Book{{ID: b.ID, Code: b.Code, Name: b.Name, Until: f.at.Add(day)}}
	if !sameBooks(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}

// TestActiveNoScope 只有角色上限而没有成员范围时不给数据。
func TestActiveNoScope(t *testing.T) {
	f := newFixture(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	e := f.seed(b, chain{})
	f.client.HcmMemberScope.DeleteOneID(e.scope.ID).ExecX(f.system())
	got, err := f.active()
	expect(t, err, nil)
	// 缺少成员范围必须返回空。
	if len(got) != 0 {
		t.Fatalf("无成员范围仍放权 %+v", got)
	}
}

// TestActiveDisabledBook 账套停用后即使证据完整也不放权。
func TestActiveDisabledBook(t *testing.T) {
	f := newFixture(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	f.seed(b, chain{})
	f.client.HcmBook.UpdateOneID(b.ID).SetStatus("DISABLED").ExecX(f.system())
	got, err := f.active()
	expect(t, err, nil)
	// 停用账套不得出现在结果中。
	if len(got) != 0 {
		t.Fatalf("停用账套仍放权 %+v", got)
	}
}

// TestActiveSubjectExact 企业、成员、角色任一不同都不得借用这条分配。
func TestActiveSubjectExact(t *testing.T) {
	f := newFixture(t)
	f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
	// 逐项替换为主体之外的企业、成员或角色。
	cases := []struct {
		name string             // 不同的主体字段
		s    adminscope.Subject // 被替换后的主体
	}{
		{"企业", adminscope.Subject{TenantID: f.tenant + 1, UserID: f.user, MembershipID: f.member, RoleID: f.role}},
		{"成员", adminscope.Subject{TenantID: f.tenant, UserID: f.user, MembershipID: f.member + 1, RoleID: f.role}},
		{"角色", adminscope.Subject{TenantID: f.tenant, UserID: f.user, MembershipID: f.member, RoleID: f.role + 1}},
	}
	// 任一主体字段不同都不能放权。
	for _, c := range cases {
		got, err := adminscope.Active(f.view(), f.client, c.s, at)
		expect(t, err, nil)
		// 不同主体不得借用本成员的分配。
		if len(got) != 0 {
			t.Fatalf("%s 不同仍放权 %+v", c.name, got)
		}
	}
}

// stitchContext 是跨账套拼接用例的共同前置：两账套各有分配，授权只在乙账套。
type stitchContext struct {
	f   *fixture           // 当前夹具
	a   *ent.HcmBook       // 甲账套
	b   *ent.HcmBook       // 乙账套
	inA *ent.HcmAssignment // 甲账套的分配
	g   *ent.HcmGrant      // 仅乙账套拥有的授权
}

// stitchCase 是一种跨账套的拼接方式。
type stitchCase struct {
	name  string                // 用例名
	place func(s stitchContext) // 写入被拼接的成员范围
}

// stitchCases 覆盖两种拼接：甲账套的分配拼乙账套的授权，乙账套的范围挂甲账套的分配。
var stitchCases = []stitchCase{
	{
		name: "甲账套分配拼乙账套授权",
		place: func(s stitchContext) {
			s.f.memberScope(s.a, chain{}, evidence{assignment: s.inA, grant: s.g})
		},
	},
	{
		name: "乙账套范围挂甲账套分配",
		place: func(s stitchContext) {
			s.f.memberScope(s.b, chain{}, evidence{assignment: s.inA, grant: s.g})
		},
	},
}

// TestActiveCrossBookStitch 分配、授权和成员范围必须落在同一账套，跨账套拼接不得放权。
func TestActiveCrossBookStitch(t *testing.T) {
	each(t, stitchCases, func(c stitchCase) string { return c.name }, func(t *testing.T, c stitchCase) {
		f := newFixture(t)
		s := stitchContext{f: f, a: f.book("ENABLED", "Asia/Shanghai"), b: f.book("ENABLED", "Asia/Shanghai")}
		s.inA = f.assignment(s.a, chain{})
		f.assignment(s.b, chain{})
		s.g = f.grant(s.b, chain{})
		c.place(s)
		got, err := f.active()
		expect(t, err, nil)
		// 拼接的证据不能放行任何账套。
		if len(got) != 0 {
			t.Fatalf("跨账套拼接仍放权 %+v", got)
		}
	})
}

// TestActiveDenyFirst 同账套上有效的显式拒绝优先于允许，即使拒绝未开菜单、没有成员范围。
func TestActiveDenyFirst(t *testing.T) {
	f := newFixture(t)
	a, b := f.book("ENABLED", "Asia/Shanghai"), f.book("ENABLED", "Asia/Shanghai")
	f.seed(a, chain{})
	f.seed(b, chain{})
	// 只在甲账套追加一条关闭菜单、未选成员范围的拒绝修订。
	f.grant(a, chain{effect: "DENY", menuOff: true, revision: 2})
	got, err := f.active()
	expect(t, err, nil)
	// 甲账套被拒绝，乙账套的完整允许不受影响。
	want := []adminscope.Book{{ID: b.ID, Code: b.Code, Name: b.Name, Until: f.at.Add(day)}}
	if !sameBooks(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}

// bindingCase 是已绑定账号的分配固定关联的一种形态。
type bindingCase struct {
	name  string                            // 用例名
	fixed func(current, stale int64) *int64 // 选择分配固定的关联，nil 表示无关联
	want  bool                              // 是否应放行
}

// bindingCases 已绑定账号只有固定到当前关联的分配放行。
var bindingCases = []bindingCase{
	{name: "固定到当前关联", fixed: func(current, _ int64) *int64 { return &current }, want: true},
	{name: "固定到已结束的旧关联", fixed: func(_, stale int64) *int64 { return &stale }},
	{name: "账号已绑定但分配无关联"},
}

// TestActiveBindingMatch 已绑定账号只沿用固定到当前关联的分配。
func TestActiveBindingMatch(t *testing.T) {
	each(t, bindingCases, func(c bindingCase) string { return c.name }, func(t *testing.T, c bindingCase) {
		f := newFixture(t)
		b := f.book("ENABLED", "Asia/Shanghai")
		stale, current := f.bindingAt(f.at.Add(-day), true), f.bindingAt(f.at.Add(-day), false)
		// 按用例选择分配固定的关联。
		fixed := chain{}
		if c.fixed != nil {
			fixed.binding = c.fixed(current, stale)
		}
		f.seed(b, fixed)
		got, err := f.active()
		expect(t, err, nil)
		// 只有当前关联相等的分配可以放行。
		if c.want != (len(got) == 1) {
			t.Fatalf("放行 %v 与预期 %v 不符", len(got) == 1, c.want)
		}
	})
}

// TestActiveUnboundInit 未关联人员的初始化管理员可以沿用无关联分配，固定了关联的分配不适用。
func TestActiveUnboundInit(t *testing.T) {
	f := newFixture(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	f.seed(b, chain{})
	// 账号没有任何人员关联时，无关联分配仍然有效。
	got, err := f.active()
	expect(t, err, nil)
	want := []adminscope.Book{{ID: b.ID, Code: b.Code, Name: b.Name, Until: f.at.Add(day)}}
	if !sameBooks(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}

// windowCase 时段用例：以指定形态写入证据链后在指定时刻读取。
type windowCase struct {
	name string    // 用例名
	c    chain     // 证据链形态
	at   time.Time // 核验时刻
	want bool      // 是否放行
}

// windowCases 覆盖三段时段的起点、终点、未生效、过期、撤销和预约撤销。
var windowCases = []windowCase{
	{name: "起点含", c: chain{assign: span{from: at}}, at: at, want: true},
	{name: "终点不含", c: chain{assign: span{until: at}}, at: at},
	{name: "分配尚未生效", c: chain{assign: span{from: at.Add(time.Hour)}}, at: at},
	{name: "分配已过期", c: chain{assign: span{until: at.Add(-time.Second)}}, at: at},
	{name: "分配已撤销", c: chain{assign: span{revoked: &at}}, at: at},
	{name: "授权已过期", c: chain{grant: span{until: at.Add(-time.Hour)}}, at: at},
	{name: "授权已撤销", c: chain{grant: span{revoked: &at}}, at: at},
	{name: "授权尚未生效", c: chain{grant: span{from: at.Add(time.Hour)}}, at: at},
	{name: "成员范围已过期", c: chain{scope: span{until: at.Add(-time.Hour)}}, at: at},
	{name: "成员范围已撤销", c: chain{scope: span{revoked: &at}}, at: at},
	{name: "预约撤销尚未到达", c: chain{scope: span{revoked: ptr(at.Add(time.Hour))}}, at: at, want: true},
	{name: "撤销时刻到达后失效", c: chain{scope: span{revoked: ptr(at.Add(time.Hour))}}, at: at.Add(time.Hour)},
}

// TestActiveWindow 分配、授权和成员范围三段时段都须含核验时刻：含起点、不含终点，撤销到达即失效。
func TestActiveWindow(t *testing.T) {
	each(t, windowCases, func(c windowCase) string { return c.name }, func(t *testing.T, c windowCase) {
		f := newFixture(t)
		f.seed(f.book("ENABLED", "Asia/Shanghai"), c.c)
		got, err := adminscope.Active(f.view(), f.client, f.subject(), c.at)
		expect(t, err, nil)
		// 时段无效的账套不得出现。
		if c.want != (len(got) == 1) {
			t.Fatalf("放行 %v 与预期 %v 不符", len(got) == 1, c.want)
		}
	})
}

// earliestCase 以一种方式缩短证据链，核对结束时刻取最早的实际结束。
type earliestCase struct {
	name  string    // 用例名
	c     chain     // 证据链形态
	until time.Time // 预期结束时刻
}

// earliestCases 分别缩短分配、授权、成员范围，并验证撤销取早且不延长。
var earliestCases = []earliestCase{
	{name: "分配最先结束", c: chain{assign: span{until: at.Add(2 * time.Hour)}}, until: at.Add(2 * time.Hour)},
	{name: "授权最先结束", c: chain{grant: span{until: at.Add(2 * time.Hour)}}, until: at.Add(2 * time.Hour)},
	{name: "成员范围最先结束", c: chain{scope: span{until: at.Add(2 * time.Hour)}}, until: at.Add(2 * time.Hour)},
	{name: "撤销早于截止", c: chain{assign: span{until: at.Add(3 * time.Hour), revoked: ptr(at.Add(time.Hour))}}, until: at.Add(time.Hour)},
	{name: "更晚的撤销不延长", c: chain{assign: span{until: at.Add(2 * time.Hour), revoked: ptr(at.Add(9 * time.Hour))}}, until: at.Add(2 * time.Hour)},
}

// TestActiveUntilEarliest 结束时刻取三段实际结束中最早的一个，撤销早于截止时以撤销为准。
func TestActiveUntilEarliest(t *testing.T) {
	each(t, earliestCases, func(c earliestCase) string { return c.name }, func(t *testing.T, c earliestCase) {
		f := newFixture(t)
		f.seed(f.book("ENABLED", "Asia/Shanghai"), c.c)
		got, err := f.active()
		expect(t, err, nil)
		// 只有一条完整证据，结束时刻必须等于预期。
		if len(got) != 1 || !got[0].Until.Equal(c.until) {
			t.Fatalf("得到 %+v，预期结束 %v", got, c.until)
		}
	})
}

// businessDayCase 指定账套时区、核验时刻和成员范围业务日，核对首尾含及时区换算。
type businessDayCase struct {
	name  string    // 用例名
	zone  string    // 账套时区
	at    time.Time // 核验时刻
	from  time.Time // 首个业务日
	to    time.Time // 末个业务日
	want  bool      // 是否放行
	until time.Time // 预期结束时刻
}

// businessDayCases 同一核验时刻在不同时区属于不同自然日，次日零点也按当地时钟换算。
var businessDayCases = []businessDayCase{
	{name: "上海当日", zone: "Asia/Shanghai", at: at, from: date(2026, 12, 17), to: date(2026, 12, 17), want: true, until: date(2026, 12, 17).Add(16 * time.Hour)},
	{name: "上海首日未到", zone: "Asia/Shanghai", at: at, from: date(2026, 12, 18), to: date(2026, 12, 31)},
	{name: "上海末日已过", zone: "Asia/Shanghai", at: at, from: date(2026, 1, 1), to: date(2026, 12, 16)},
	{name: "洛杉矶当日", zone: "America/Los_Angeles", at: at, from: date(2026, 12, 17), to: date(2026, 12, 17), want: true, until: date(2026, 12, 18).Add(8 * time.Hour)},
	{name: "基里巴斯已是次日", zone: "Pacific/Kiritimati", at: at, from: date(2026, 12, 17), to: date(2026, 12, 17)},
	{name: "柏林夏令时结束日", zone: "Europe/Berlin", at: date(2026, 10, 25).Add(12 * time.Hour), from: date(2026, 10, 25), to: date(2026, 10, 25), want: true, until: date(2026, 10, 25).Add(23 * time.Hour)},
}

// TestActiveUntilBusinessDay 成员范围业务日含首尾并按账套时区判断，结束时刻取末个业务日的次日零点。
func TestActiveUntilBusinessDay(t *testing.T) {
	each(t, businessDayCases, func(c businessDayCase) string { return c.name }, func(t *testing.T, c businessDayCase) {
		f := newFixture(t)
		f.at = c.at
		f.seed(f.book("ENABLED", c.zone), chain{from: c.from, to: c.to})
		got, err := f.active()
		expect(t, err, nil)
		// 核对放行结果及结束时刻。
		if c.want != (len(got) == 1) || c.want && !got[0].Until.Equal(c.until) {
			t.Fatalf("得到 %+v，预期放行 %v 结束 %v", got, c.want, c.until)
		}
	})
}

// TestActiveBindingStart 尚未开始的关联不是当前关联，账号在核验时刻按未绑定处理。
func TestActiveBindingStart(t *testing.T) {
	f := newFixture(t)
	future := f.bindingAt(at.Add(time.Hour), false)
	// 固定到未来关联的分配不适用。
	seeded := f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{binding: &future})
	got, err := f.active()
	expect(t, err, nil)
	// 未来关联不能让分配生效。
	if len(got) != 0 {
		t.Fatalf("未来关联仍放行 %+v", got)
	}
	f.client.HcmAssignment.UpdateOneID(seeded.assignment.ID).ClearBindingID().ExecX(f.system())
	got, err = f.active()
	expect(t, err, nil)
	// 账号在核验时刻尚未绑定，无关联的初始化分配可以沿用。
	if len(got) != 1 {
		t.Fatalf("未开始关联被当作已绑定 %+v", got)
	}
}

// TestActiveBindingAmbiguous 账号出现多条当前关联时不擅自选取首条，直接不放权。
func TestActiveBindingAmbiguous(t *testing.T) {
	f := newFixture(t)
	f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
	// 模拟约束失效：移除当前关联的唯一索引后写入两条当前关联。
	_, err := f.db.ExecContext(f.system(), "DROP INDEX ux_hcm_binding_current")
	expect(t, err, nil)
	f.bindingAt(f.at.Add(-day), false)
	f.bindingAt(f.at.Add(-day), false)
	got, err := f.active()
	expect(t, err, nil)
	// 关联不唯一时无法确定身份。
	if len(got) != 0 {
		t.Fatalf("多条当前关联仍放权 %+v", got)
	}
}

// catalogCase 以一种方式破坏平台目录或授权对目录的引用。
type catalogCase struct {
	name   string                            // 用例名
	broken func(f *fixture, g *ent.HcmGrant) // 破坏方式
}

// catalogCases 覆盖权限与菜单的删除、停用、软删除、编码或名称路径不符，以及引用错位和菜单不唯一。
var catalogCases = []catalogCase{
	{name: "权限已删除", broken: func(f *fixture, g *ent.HcmGrant) {
		f.client.Permission.DeleteOneID(f.perm).ExecX(f.system())
	}},
	{name: "权限已停用", broken: func(f *fixture, g *ent.HcmGrant) {
		f.client.Permission.UpdateOneID(f.perm).SetStatus(permission.StatusOff).ExecX(f.system())
	}},
	{name: "权限已软删除", broken: func(f *fixture, g *ent.HcmGrant) {
		f.client.Permission.UpdateOneID(f.perm).SetDeletedAt(at).ExecX(f.system())
	}},
	{name: "权限编码不符", broken: func(f *fixture, g *ent.HcmGrant) {
		f.client.Permission.UpdateOneID(f.perm).SetCode("hcm:other:manage").ExecX(f.system())
	}},
	{name: "授权引用了别的权限", broken: func(f *fixture, g *ent.HcmGrant) {
		f.client.HcmGrant.UpdateOneID(g.ID).SetPermissionID(int64(f.perm) + 100).ExecX(f.system())
	}},
	{name: "菜单已删除", broken: func(f *fixture, g *ent.HcmGrant) {
		f.client.Menu.DeleteOneID(f.menu).ExecX(f.system())
	}},
	{name: "菜单已停用", broken: func(f *fixture, g *ent.HcmGrant) {
		f.client.Menu.UpdateOneID(f.menu).SetStatus(menu.StatusOff).ExecX(f.system())
	}},
	{name: "菜单已软删除", broken: func(f *fixture, g *ent.HcmGrant) {
		f.client.Menu.UpdateOneID(f.menu).SetDeletedAt(at).ExecX(f.system())
	}},
	{name: "菜单名称不符", broken: func(f *fixture, g *ent.HcmGrant) {
		f.client.Menu.UpdateOneID(f.menu).SetName("Other").ExecX(f.system())
	}},
	{name: "菜单路径不符", broken: func(f *fixture, g *ent.HcmGrant) {
		f.client.Menu.UpdateOneID(f.menu).SetPath("/other").ExecX(f.system())
	}},
	{name: "授权引用了别的菜单", broken: func(f *fixture, g *ent.HcmGrant) {
		f.client.HcmGrant.UpdateOneID(g.ID).SetMenuID(int64(f.menu) + 100).ExecX(f.system())
	}},
	{name: "同名同路径菜单不唯一", broken: func(f *fixture, g *ent.HcmGrant) {
		f.client.Menu.Create().SetName("Hcm").SetPath("/hcm").SaveX(f.system())
	}},
}

// TestActiveCatalog 授权引用的权限和菜单必须命中真实、有效且唯一的平台目录。
func TestActiveCatalog(t *testing.T) {
	each(t, catalogCases, func(c catalogCase) string { return c.name }, func(t *testing.T, c catalogCase) {
		f := newFixture(t)
		e := f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
		c.broken(f, e.grant)
		got, err := f.active()
		expect(t, err, nil)
		// 目录引用无效的授权不能放行。
		if len(got) != 0 {
			t.Fatalf("目录引用无效仍放权 %+v", got)
		}
	})
}

// TestActiveTwoBooks 两个账套各有完整证据时都放行，按标识升序各输出一条。
func TestActiveTwoBooks(t *testing.T) {
	f := newFixture(t)
	first, second := f.book("ENABLED", "Asia/Shanghai"), f.book("ENABLED", "Asia/Shanghai")
	// 先为后建的账套准备证据，输出仍须按标识升序。
	f.seed(second, chain{})
	earlier := f.seed(first, chain{})
	// 数据异常时同一账套可能出现重叠的成员范围，也只输出一条。
	f.memberScope(first, chain{scope: span{until: at.Add(2 * time.Hour)}}, earlier)
	got, err := f.active()
	expect(t, err, nil)
	// 升序、去重；结束时刻取分配、授权和成员范围中最早的一个。
	want := []adminscope.Book{
		{ID: first.ID, Code: first.Code, Name: first.Name, Until: at.Add(day)},
		{ID: second.ID, Code: second.Code, Name: second.Name, Until: at.Add(day)},
	}
	if !sameBooks(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}

// TestActiveUntilLatest 同一账套同时有多条完整证据时任一条仍有效即可继续管理，结束时刻取较晚的一条。
func TestActiveUntilLatest(t *testing.T) {
	f := newFixture(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	e := f.seed(b, chain{scope: span{until: at.Add(2 * time.Hour)}})
	f.memberScope(b, chain{scope: span{until: at.Add(5 * time.Hour)}}, e)
	got, err := f.active()
	expect(t, err, nil)
	// 两条证据都含核验时刻，取较晚的结束时刻。
	want := []adminscope.Book{{ID: b.ID, Code: b.Code, Name: b.Name, Until: at.Add(5 * time.Hour)}}
	if !sameBooks(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}

// zeroCase 把主体的一个字段清零。
type zeroCase struct {
	name string                                        // 被清零的字段
	zero func(s adminscope.Subject) adminscope.Subject // 清零方式
}

// zeroFields 覆盖主体的企业、账号、成员和角色。
var zeroFields = []zeroCase{
	{name: "企业", zero: func(s adminscope.Subject) adminscope.Subject { s.TenantID = 0; return s }},
	{name: "账号", zero: func(s adminscope.Subject) adminscope.Subject { s.UserID = 0; return s }},
	{name: "成员", zero: func(s adminscope.Subject) adminscope.Subject { s.MembershipID = 0; return s }},
	{name: "角色", zero: func(s adminscope.Subject) adminscope.Subject { s.RoleID = 0; return s }},
}

// TestActiveSubjectZero 主体的企业、账号、成员、角色或核验时刻为零值时不得放权。
func TestActiveSubjectZero(t *testing.T) {
	f := newFixture(t)
	f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
	// 逐项核对零值主体。
	for _, c := range zeroFields {
		got, err := adminscope.Active(f.view(), f.client, c.zero(f.subject()), at)
		expect(t, err, nil)
		// 任一零值都不能放权。
		if len(got) != 0 {
			t.Fatalf("%s 为零仍放权 %+v", c.name, got)
		}
	}
	// 核验时刻为零同样不能放权。
	got, err := adminscope.Active(f.view(), f.client, f.subject(), time.Time{})
	expect(t, err, nil)
	if len(got) != 0 {
		t.Fatalf("核验时刻为零仍放权 %+v", got)
	}
}

// TestActiveNilCall 空客户端或空上下文不得放权，也不访问数据。
func TestActiveNilCall(t *testing.T) {
	f := newFixture(t)
	f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
	// 空客户端直接返回空。
	got, err := adminscope.Active(f.view(), nil, f.subject(), at)
	expect(t, err, nil)
	if len(got) != 0 {
		t.Fatalf("空客户端仍放权 %+v", got)
	}
	// 空上下文同样返回空。
	got, err = adminscope.Active(nil, f.client, f.subject(), at) //nolint:staticcheck // 专门验证空上下文被拒绝，必须传 nil。
	expect(t, err, nil)
	if len(got) != 0 {
		t.Fatalf("空上下文仍放权 %+v", got)
	}
}

// faultCase 指定注入依赖故障的模型。
type faultCase struct {
	name  string                             // 用例名
	model func(*ent.Client, ent.Interceptor) // 为模型挂接拦截器
}

// faultCases 为九个读取步骤各自涉及的模型注入故障。
var faultCases = []faultCase{
	{name: "人员关联", model: func(c *ent.Client, i ent.Interceptor) { c.HcmPersonBinding.Intercept(i) }},
	{name: "分配", model: func(c *ent.Client, i ent.Interceptor) { c.HcmAssignment.Intercept(i) }},
	{name: "权限目录", model: func(c *ent.Client, i ent.Interceptor) { c.Permission.Intercept(i) }},
	{name: "菜单目录", model: func(c *ent.Client, i ent.Interceptor) { c.Menu.Intercept(i) }},
	{name: "授权", model: func(c *ent.Client, i ent.Interceptor) { c.HcmGrant.Intercept(i) }},
	{name: "账套", model: func(c *ent.Client, i ent.Interceptor) { c.HcmBook.Intercept(i) }},
	{name: "成员范围", model: func(c *ent.Client, i ent.Interceptor) { c.HcmMemberScope.Intercept(i) }},
	{name: "权限菜单关联", model: func(c *ent.Client, i ent.Interceptor) { c.PermissionMenu.Intercept(i) }},
	{name: "角色权限关联", model: func(c *ent.Client, i ent.Interceptor) { c.RolePermission.Intercept(i) }},
}

// TestActiveFault 任一步读取失败都返回受控错误并保留底层原因，不返回任何账套。
func TestActiveFault(t *testing.T) {
	boom := errors.New("模拟依赖故障")
	each(t, faultCases, func(c faultCase) string { return c.name }, func(t *testing.T, c faultCase) {
		f := newFixture(t)
		f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
		// 让指定模型的查询直接失败。
		c.model(f.client, ent.InterceptFunc(func(ent.Querier) ent.Querier {
			return ent.QuerierFunc(func(context.Context, ent.Query) (ent.Value, error) { return nil, boom })
		}))
		got, err := f.active()
		expect(t, err, adminscope.ErrUnavailable)
		// 故障时不得返回部分账套，对外文案固定，底层原因保留。
		if len(got) != 0 || !errors.Is(err, boom) || err.Error() != adminscope.ErrUnavailable.Error() {
			t.Fatalf("故障处理不符 %+v %v", got, err)
		}
	})
}

// shapeCase 是管理域的一处形态偏离，其余保持合法。
type shapeCase struct {
	name string // 用例名
	c    chain  // 证据链形态
	zone string // 账套时区，零值为上海
}

// shapeCases 覆盖授权的菜单、上限、状态集、字段策略、流程和键，成员范围的类型、键、下级、工资组，以及账套时区。
var shapeCases = []shapeCase{
	{name: "允许未开菜单", c: chain{menuOff: true}},
	{name: "上限不含本账套", c: chain{ceiling: `["999"]`}},
	{name: "上限不是数组", c: chain{ceiling: `{"book":"1"}`}},
	{name: "上限元素不是字符串", c: chain{ceiling: `[1]`}},
	{name: "上限为空值", c: chain{ceiling: `null`}},
	{name: "状态集多出停用", c: chain{states: `["ENABLED","DISABLED"]`}},
	{name: "状态集为空", c: chain{states: `[]`}},
	{name: "状态集不是启用", c: chain{states: `["DRAFT"]`}},
	{name: "字段策略非空", c: chain{fields: `{"name":["read"]}`}},
	{name: "字段策略不是对象", c: chain{fields: `[]`}},
	{name: "带流程动作", c: chain{flow: "submit"}},
	{name: "范围类型不是账套", c: chain{kind: "STORE"}},
	{name: "范围键不是本账套", c: chain{key: "999"}},
	{name: "范围包含下级", c: chain{children: true}},
	{name: "范围带工资组", c: chain{group: "g1"}},
	{name: "时区无法识别", zone: "Mars/Olympus"},
	{name: "时区不是 IANA 名称", zone: "Local"},
	{name: "规则不符", c: chain{rule: "hcm:other"}},
	{name: "资源不符", c: chain{resource: "hcm.other"}},
	{name: "动作不符", c: chain{action: "view"}},
	{name: "效果未知", c: chain{effect: "MAYBE"}},
}

// TestActiveShape 管理域结构固定：授权、成员范围或账套任一形态未知或偏离都不放权。
func TestActiveShape(t *testing.T) {
	each(t, shapeCases, func(c shapeCase) string { return c.name }, func(t *testing.T, c shapeCase) {
		f := newFixture(t)
		f.seed(f.book("ENABLED", or(c.zone, "Asia/Shanghai")), c.c)
		got, err := f.active()
		expect(t, err, nil)
		// 未知形态不能放行任何账套。
		if len(got) != 0 {
			t.Fatalf("未知形态仍放行 %+v", got)
		}
	})
}

// denyShapeCase 是一条形态不满足管理域的拒绝修订。
type denyShapeCase struct {
	name string // 用例名
	c    chain  // 拒绝修订形态
}

// denyShapes 的拒绝修订上限不含本账套、状态集不含启用或带流程动作，都不应生效。
var denyShapes = []denyShapeCase{
	{name: "上限不含本账套", c: chain{ceiling: `["999"]`}},
	{name: "状态集不含启用", c: chain{states: `["DISABLED"]`}},
	{name: "带流程动作", c: chain{flow: "submit"}},
}

// TestActiveDenyShape 拒绝只在上限含本账套、状态集含启用且不涉及流程时生效，否则不影响完整的允许。
func TestActiveDenyShape(t *testing.T) {
	each(t, denyShapes, func(c denyShapeCase) string { return c.name }, func(t *testing.T, c denyShapeCase) {
		f := newFixture(t)
		b := f.book("ENABLED", "Asia/Shanghai")
		f.seed(b, chain{})
		// 追加一条关闭菜单、未选成员范围的拒绝修订。
		deny := c.c
		deny.effect, deny.revision, deny.menuOff = "DENY", 2, true
		f.grant(b, deny)
		got, err := f.active()
		expect(t, err, nil)
		// 拒绝不适用时完整的允许照常生效。
		if !sameBooks(got, allowed(b)) {
			t.Fatalf("得到 %+v，预期 %+v", got, allowed(b))
		}
	})
}

// relationCase 以一种方式让平台关联失效或指向错误的对象。
type relationCase struct {
	name   string           // 用例名
	broken func(f *fixture) // 破坏方式
}

// relationCases 覆盖权限菜单关联和角色权限关联的缺失、软删除与错位，以及角色权限关联的停用和拒绝。
var relationCases = []relationCase{
	{name: "权限菜单关联缺失", broken: func(f *fixture) {
		f.client.PermissionMenu.Delete().Where(permissionmenu.PermissionIDEQ(f.perm)).ExecX(f.system())
	}},
	{name: "权限菜单关联已软删除", broken: func(f *fixture) {
		f.client.PermissionMenu.Update().Where(permissionmenu.PermissionIDEQ(f.perm)).SetDeletedAt(at).ExecX(f.system())
	}},
	{name: "权限菜单关联指向别的菜单", broken: func(f *fixture) {
		f.client.PermissionMenu.Update().Where(permissionmenu.PermissionIDEQ(f.perm)).SetMenuID(f.menu + 100).ExecX(f.system())
	}},
	{name: "权限菜单关联属于别的权限", broken: func(f *fixture) {
		f.client.PermissionMenu.Update().Where(permissionmenu.PermissionIDEQ(f.perm)).SetPermissionID(f.perm + 100).ExecX(f.system())
	}},
	{name: "角色权限关联缺失", broken: func(f *fixture) {
		f.client.RolePermission.Delete().Where(rolepermission.RoleIDEQ(f.role)).ExecX(f.system())
	}},
	{name: "角色权限关联已软删除", broken: func(f *fixture) {
		f.client.RolePermission.Update().Where(rolepermission.RoleIDEQ(f.role)).SetDeletedAt(at).ExecX(f.system())
	}},
	{name: "角色权限关联已停用", broken: func(f *fixture) {
		f.client.RolePermission.Update().Where(rolepermission.RoleIDEQ(f.role)).SetStatus(rolepermission.StatusOff).ExecX(f.system())
	}},
	{name: "角色权限关联效果为拒绝", broken: func(f *fixture) {
		f.client.RolePermission.Update().Where(rolepermission.RoleIDEQ(f.role)).SetEffect(rolepermission.EffectDeny).ExecX(f.system())
	}},
	{name: "角色权限关联属于别的角色", broken: func(f *fixture) {
		f.client.RolePermission.Update().Where(rolepermission.RoleIDEQ(f.role)).SetRoleID(f.role + 100).ExecX(f.system())
	}},
	{name: "角色权限关联属于别的企业", broken: func(f *fixture) {
		// 企业列不可修改，删掉正确关联后以别的企业为同一角色重建。
		f.client.RolePermission.Delete().Where(rolepermission.RoleIDEQ(f.role)).ExecX(f.system())
		f.linkRoleAs(f.tenant+100, f.role)
	}},
}

// TestActiveRelations 权限与菜单之间、本企业当前角色与权限之间的平台关联任一失效或关系错误都不放权。
func TestActiveRelations(t *testing.T) {
	each(t, relationCases, func(c relationCase) string { return c.name }, func(t *testing.T, c relationCase) {
		f := newFixture(t)
		f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
		c.broken(f)
		got, err := f.active()
		expect(t, err, nil)
		// 平台关联失效或关系错误时没有完整证据。
		if len(got) != 0 {
			t.Fatalf("平台关联失效仍放权 %+v", got)
		}
	})
}

// nameOnlyCase 构造平台角色的名称或编码像系统管理员、但当前角色没有真实权限关联的情形。
type nameOnlyCase struct {
	name    string           // 用例名
	arrange func(f *fixture) // 构造方式
}

// nameOnlyCases 两种情形：别的角色使用管理员的名称和编码并持有权限关联；本角色改用管理员的名称和编码但没有权限关联。
var nameOnlyCases = []nameOnlyCase{
	{
		name: "别的角色叫系统管理员",
		arrange: func(f *fixture) {
			// 当前角色自己的权限关联被移除。
			f.client.RolePermission.Delete().Where(rolepermission.RoleIDEQ(f.role)).ExecX(f.system())
			// 另一个平台角色的名称和编码都是系统管理员，并真实持有权限关联。
			named := f.client.Role.Create().SetTenantID(f.tenant).SetName("系统管理员").SetCode("platform:admin").
				SetType(role.TypeTenant).SetIsProtected(true).SetStatus(role.StatusOn).SaveX(f.system())
			f.linkRole(named.ID)
		},
	},
	{
		name: "本角色叫系统管理员但没有权限关联",
		arrange: func(f *fixture) {
			// 当前角色改用系统管理员的名称和编码，但不持有权限关联。
			f.client.Role.UpdateOneID(f.role).SetName("系统管理员").SetCode("platform:admin").SetIsProtected(true).ExecX(f.system())
			f.client.RolePermission.Delete().Where(rolepermission.RoleIDEQ(f.role)).ExecX(f.system())
		},
	},
}

// TestActiveNoGrantByRoleName 禁止按平台角色名称或编码放权：只有当前角色自己的真实权限关联才构成授权。
func TestActiveNoGrantByRoleName(t *testing.T) {
	each(t, nameOnlyCases, func(c nameOnlyCase) string { return c.name }, func(t *testing.T, c nameOnlyCase) {
		f := newFixture(t)
		b := f.book("ENABLED", "Asia/Shanghai")
		f.seed(b, chain{})
		c.arrange(f)
		got, err := f.active()
		expect(t, err, nil)
		// 名称或编码像系统管理员不能替代当前角色的权限关联。
		if len(got) != 0 {
			t.Fatalf("仅凭角色名称或编码放权 %+v", got)
		}
		// 补回当前角色的真实权限关联后才放行。
		f.linkRole(f.role)
		got, err = f.active()
		expect(t, err, nil)
		if !sameBooks(got, allowed(b)) {
			t.Fatalf("得到 %+v，预期 %+v", got, allowed(b))
		}
	})
}
