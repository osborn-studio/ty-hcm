// 首个管理账套的成功路径：数据可按新账套回读，结构固定且不含业务授权。
package adminseed

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/data/ent/permissionmenu"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
)

// TestAdminSeedCreatesManagedBook 成功后按新账套回读账套、目录关联、授权、分配和管理范围。
func TestAdminSeedCreatesManagedBook(t *testing.T) {
	f := newFixture(t)
	in := f.input()
	id, err := f.seed(t, in, true)
	expect(t, err, nil)
	// 新账套标识由数据库分配，不取默认或首条账套。
	if id <= 0 {
		t.Fatalf("未返回新账套标识 %d", id)
	}
	s := f.load(t, id)
	checkBook(t, in, s.book)
	checkGrant(t, in, s)
	checkConditions(t, f, in, s)
	checkAssignment(t, in, s)
	checkScope(t, in, s)
	checkCatalog(t, f, in, s.grant)
}

// TestAdminSeedNeedsOuterViewer 不自行注入系统视图，缺少外层视图时拒绝且不落库。
func TestAdminSeedNeedsOuterViewer(t *testing.T) {
	f := newFixture(t)
	tx, err := f.client.Tx(sysContext(t))
	expect(t, err, nil)
	// 仅使用不带视图的上下文调用。
	_, err = Create(t.Context(), tx, f.input())
	expect(t, tx.Rollback(), nil)
	if err == nil {
		t.Fatal("缺少外层视图仍然写入")
	}
	expectEmpty(t, f.residue(t))
}

// checkBook 账套属于指定企业，启用并保留显式编号、名称和时区。
func checkBook(t *testing.T, in Input, b *ent.HcmBook) {
	t.Helper()
	// 状态固定启用，编号和名称不得被默认值替换。
	if b.TenantID != int64(in.TenantID) || b.Status != "ENABLED" || b.TimeZone != in.TimeZone ||
		b.Code != in.Code || b.Name != in.Name {
		t.Fatalf("账套错误 %+v", b)
	}
}

// checkGrant 管理授权只含平台管理动作，起止为含起点不含终点。
func checkGrant(t *testing.T, in Input, s seeded) {
	t.Helper()
	g := s.grant
	// 固定的管理域授权结构，不涉及流程。
	if g.TenantID != int64(in.TenantID) || g.BookID != s.book.ID || g.RoleID != int64(in.RoleID) ||
		g.RuleKey != "hcm:platform:manage" || g.RevisionNo != 1 || g.ResourceCode != "hcm.platform" ||
		g.ActionCode != "manage" || g.Effect != "ALLOW" || !g.MenuEnabled || g.Reason != in.Evidence ||
		g.RevokedAt != nil || g.FlowAction != nil || g.NodeCode != nil {
		t.Fatalf("授权结构错误 %+v", g)
	}
	if !g.ValidFrom.Equal(in.From) || !g.ValidUntil.Equal(in.Until) {
		t.Fatalf("授权有效期错误 %s %s", g.ValidFrom, g.ValidUntil)
	}
}

// checkConditions 字段策略为空映射、状态仅 ENABLED、上限为账套标识字符串，且没有其他授权。
func checkConditions(t *testing.T, f *fixture, in Input, s seeded) {
	t.Helper()
	var fields map[string]string
	var states, ceiling []string
	decode(t, s.grant.FieldPolicy, &fields)
	decode(t, s.grant.StateSet, &states)
	decode(t, s.grant.Ceiling, &ceiling)
	// 无字段的动作显式给空映射，上限只含本账套。
	if len(fields) != 0 || len(states) != 1 || states[0] != "ENABLED" || len(ceiling) != 1 || ceiling[0] != scopeKey(s) {
		t.Fatalf("授权条件错误 %s %s %s", s.grant.FieldPolicy, s.grant.StateSet, s.grant.Ceiling)
	}
	// 全库只允许这一条授权，不得给真实业务数据授权。
	// 授权表没有租户隐私策略，显式按本企业统计。
	n := f.client.HcmGrant.Query().Where(hcmgrant.TenantID(int64(in.TenantID))).CountX(sysContext(t))
	if n != 1 {
		t.Fatalf("多出授权，共 %d 条", n)
	}
}

// checkAssignment 初始分配指向输入指定的成员和角色，无人员绑定时不伪造关联。
func checkAssignment(t *testing.T, in Input, s seeded) {
	t.Helper()
	a := s.assignment
	// 分配人、依据和有效期均取自显式输入。
	if a.TenantID != int64(in.TenantID) || a.BookID != s.book.ID || a.MembershipID != int64(in.MembershipID) ||
		a.RoleID != int64(in.RoleID) || a.AssignedBy != int64(in.UserID) || a.BindingID != nil || a.Reason != in.Evidence {
		t.Fatalf("分配错误 %+v", a)
	}
	if !a.ValidFrom.Equal(in.From) || !a.ValidUntil.Equal(in.Until) || a.RevokedAt != nil {
		t.Fatalf("分配有效期错误 %s %s", a.ValidFrom, a.ValidUntil)
	}
}

// checkScope 管理范围等于该账套，不含下级和工资组，业务日取时区自然日首尾含。
func checkScope(t *testing.T, in Input, s seeded) {
	t.Helper()
	sc := s.scope
	// 范围必须同时挂接同账套的分配和同一角色的授权。
	if sc.TenantID != int64(in.TenantID) || sc.BookID != s.book.ID || sc.AssignmentID != s.assignment.ID ||
		sc.GrantID != s.grant.ID || sc.RoleID != int64(in.RoleID) || sc.ScopeKind != "BOOK" || sc.ScopeKey != scopeKey(s) {
		t.Fatalf("范围错误 %+v", sc)
	}
	if sc.IncludeChildren || sc.GroupKey != nil || sc.SourceVersion == "" || sc.Reason != in.Evidence {
		t.Fatalf("范围属性错误 %+v", sc)
	}
	// 时间含起点不含终点，自然日首尾含：终点为零点时末日为前一天。
	if !sc.ValidFrom.Equal(in.From) || !sc.ValidUntil.Equal(in.Until) ||
		sc.DateFrom.Format(time.DateOnly) != "2026-12-17" || sc.DateTo.Format(time.DateOnly) != "2027-12-17" {
		t.Fatalf("范围有效期错误 %s %s", sc.DateFrom, sc.DateTo)
	}
}

// checkCatalog 授权引用真实且启用的权限码和 Hcm 菜单，并保留显式名称与路径。
func checkCatalog(t *testing.T, f *fixture, in Input, g *ent.HcmGrant) {
	t.Helper()
	ctx := sysContext(t)
	p, err := f.client.Permission.Query().Where(permission.Code("hcm:platform:manage"), permission.DeletedAtIsNil()).Only(ctx)
	expect(t, err, nil)
	m, err := f.client.Menu.Query().Where(menu.Name("Hcm"), menu.Path("/hcm"), menu.DeletedAtIsNil()).Only(ctx)
	expect(t, err, nil)
	// 授权必须指向真实目录，两者均启用。
	if int64(p.ID) != g.PermissionID || int64(m.ID) != g.MenuID || !isOn(p.Status) || !isOn(m.Status) {
		t.Fatalf("目录引用错误 %+v %+v", p, m)
	}
	// 权限与菜单、本企业角色与权限各恰好一条有效关联。
	_, err = f.client.PermissionMenu.Query().Where(permissionmenu.PermissionID(p.ID), permissionmenu.MenuID(m.ID)).Only(ctx)
	expect(t, err, nil)
	rp, err := f.client.RolePermission.Query().Where(rolepermission.TenantID(in.TenantID), rolepermission.RoleID(in.RoleID),
		rolepermission.PermissionID(p.ID), rolepermission.DeletedAtIsNil()).Only(ctx)
	expect(t, err, nil)
	if rp.Effect == nil || *rp.Effect != rolepermission.EffectAllow || !isOn(rp.Status) {
		t.Fatalf("角色权限关联错误 %+v", rp)
	}
}

// isOn 判断可选的启用状态枚举存在且为 ON。
func isOn[T ~string](status *T) bool {
	return status != nil && *status == T("ON")
}

// TestAdminSeedUsesBookTimeZoneDays 业务日按账套时区的自然日计算并以 UTC 零点写入，不按 UTC、服务器时区或输入自带的时区截取。
func TestAdminSeedUsesBookTimeZoneDays(t *testing.T) {
	for name, c := range zoneCases(t) {
		t.Run(name, func(t *testing.T) {
			checkZoneDays(t, newFixture(t), c)
		})
	}
}

// checkZoneDays 以样本的时区和起止时刻初始化，并核对两个日期列及其 UTC 零点写入。
func checkZoneDays(t *testing.T, f *fixture, c zoneCase) {
	t.Helper()
	in := f.input()
	in.TimeZone, in.From, in.Until = c.zone, c.from, c.until
	id, err := f.seed(t, in, true)
	expect(t, err, nil)
	s := f.load(t, id)
	// 首个业务日为起点的当地日历日，终点零点不含故末日为其前一天。
	expectDay(t, s.scope.DateFrom, c.first)
	expectDay(t, s.scope.DateTo, c.last)
	// 授权时段仍为原始时点，不随时区换算。
	checkGrant(t, in, s)
}

// zoneCase 一组按账套时区核算业务日的样本。
type zoneCase struct {
	zone  string    // 账套的 IANA 时区
	from  time.Time // 授权起点，可带任意时区
	until time.Time // 授权终点，在账套时区为自然日零点
	first string    // 首个业务日
	last  string    // 末个业务日
}

// zoneCases 合并各时区样本，起点的 UTC 日期与账套时区的自然日不同，用于排除按 UTC 计算业务日。
func zoneCases(t *testing.T) map[string]zoneCase {
	t.Helper()
	cases := offsetZoneCases()
	// 追加输入自带时区与账套时区不同的样本。
	for name, c := range ownZoneCases(t) {
		cases[name] = c
	}
	return cases
}

// offsetZoneCases 起止以 UTC 时刻传入，覆盖正负偏移、UTC-12 与 UTC+14 极值和非整点偏移。
func offsetZoneCases() map[string]zoneCase {
	utc := func(y int, mo time.Month, d, h int) time.Time {
		return time.Date(y, mo, d, h, 0, 0, 0, time.UTC)
	}
	return map[string]zoneCase{
		// 东八区起点已是次日凌晨，终点为东八区 1 月 3 日零点。
		"UTC+8": {"Asia/Shanghai", utc(2026, 12, 17, 18), utc(2027, 1, 2, 16), "2026-12-18", "2027-01-02"},
		// 西五区起点仍是前一日晚间，终点为西五区 1 月 3 日零点。
		"UTC-5": {"America/New_York", utc(2026, 12, 18, 3), utc(2027, 1, 3, 5), "2026-12-17", "2027-01-02"},
		// UTC-12 最晚进入新的一天，终点为该时区 1 月 3 日零点，即 UTC 当日 12:00。
		"UTC-12": {"Etc/GMT+12", utc(2026, 12, 18, 3), utc(2027, 1, 3, 12), "2026-12-17", "2027-01-02"},
		// UTC+14 最早进入新的一天，终点为该时区 1 月 3 日零点，即 UTC 前一日 10:00。
		"UTC+14": {"Pacific/Kiritimati", utc(2026, 12, 17, 18), utc(2027, 1, 2, 10), "2026-12-18", "2027-01-02"},
		// 非整点偏移 +5:45，起点在该时区已是次日 00:45，终点为零点即 UTC 18:15。
		"UTC+5:45": {"Asia/Kathmandu", utc(2026, 12, 17, 19), time.Date(2027, 1, 2, 18, 15, 0, 0, time.UTC),
			"2026-12-18", "2027-01-02"},
	}
}

// ownZoneCases 起止时刻自带其他时区；若按输入自带时区截取会分别得到 12-19 和 01-03。
// 时区只用整点偏移，因为内存 SQLite 驱动按 t.String() 文本回读，无法解析 +0545 这类缩写。
func ownZoneCases(t *testing.T) map[string]zoneCase {
	t.Helper()
	kiritimati, err := time.LoadLocation("Pacific/Kiritimati")
	expect(t, err, nil)
	east, err := time.LoadLocation("Etc/GMT-5")
	expect(t, err, nil)
	// 起点以 UTC+14 的 00:30 表示，终点以 UTC+5 的 17:00 表示，在账套时区 UTC-12 分别为前一日 22:30 和零点。
	return map[string]zoneCase{
		"输入自带时区异于账套时区": {"Etc/GMT+12", time.Date(2026, 12, 19, 0, 30, 0, 0, kiritimati),
			time.Date(2027, 1, 3, 17, 0, 0, 0, east), "2026-12-17", "2027-01-02"},
	}
}

// TestAdminSeedKeepsCurrentBinding 账号已有当前人员绑定时，分配必须显式固定该次关联，不得默默写成空绑定。
func TestAdminSeedKeepsCurrentBinding(t *testing.T) {
	f := newFixture(t)
	ctx := sysContext(t)
	// 另建一个已结束的历史绑定，确保只取当前关联。
	f.client.HcmPersonBinding.Create().SetUserID(int64(f.user.ID)).SetPersonKey("synthetic-ended").SetEvidenceRef("合成").
		SetBoundAt(time.Now().Add(-time.Hour)).SetEndedAt(time.Now().Add(-time.Minute)).SaveX(ctx)
	current := f.client.HcmPersonBinding.Create().SetUserID(int64(f.user.ID)).SetPersonKey("synthetic-current").
		SetEvidenceRef("合成").SaveX(ctx)
	in := f.input()
	id, err := f.seed(t, in, true)
	expect(t, err, nil)
	s := f.load(t, id)
	// 分配固定到当前人员关联。
	if s.assignment.BindingID == nil || *s.assignment.BindingID != current.ID {
		t.Fatalf("未固定当前人员关联 %+v", s.assignment)
	}
	// 审计摘要同步记录当次人员关联。
	var d auditDetails
	decode(t, initialEvent(t, f, in, id).Details, &d)
	if d.BindingID == nil || *d.BindingID != current.ID {
		t.Fatalf("审计未记录人员关联 %+v", d)
	}
}

// TestAdminSeedIgnoresEndedBinding 只存在已结束的历史绑定时，受控管理员按无人员绑定处理。
func TestAdminSeedIgnoresEndedBinding(t *testing.T) {
	f := newFixture(t)
	ctx := sysContext(t)
	f.client.HcmPersonBinding.Create().SetUserID(int64(f.user.ID)).SetPersonKey("synthetic-ended").SetEvidenceRef("合成").
		SetBoundAt(time.Now().Add(-time.Hour)).SetEndedAt(time.Now().Add(-time.Minute)).SaveX(ctx)
	id, err := f.seed(t, f.input(), true)
	expect(t, err, nil)
	// 已结束的关联不得被当作当次人员关联。
	if a := f.load(t, id).assignment; a.BindingID != nil {
		t.Fatalf("沿用了已结束的关联 %+v", a)
	}
}

// TestAdminSeedRejectsMissingTx 未提供调用方事务时按输入不合法拒绝，不在空事务上崩溃。
func TestAdminSeedRejectsMissingTx(t *testing.T) {
	f := newFixture(t)
	_, err := Create(sysContext(t), nil, f.input())
	expect(t, err, ErrInvalid)
	expectEmpty(t, f.residue(t))
}
