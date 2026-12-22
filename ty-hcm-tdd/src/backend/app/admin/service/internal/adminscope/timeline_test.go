// 管理时段验收测试：按企业批量取回受保护系统管理员预设从核验时刻起的实际覆盖区间。
package adminscope_test

import (
	"crypto/rand"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
)

// admin 是一名证据齐全的合成管理员的平台身份。
type admin struct {
	user   uint32 // 账号
	member uint32 // 成员
}

// timelineFixture 在现有夹具上把角色改为受保护的系统管理员预设，并为管理员补齐身份前提。
type timelineFixture struct {
	*fixture       // 平台身份、目录与证据写入工具
	actor    admin // 夹具自带账号对应的管理员
}

// newTimeline 建立带系统管理员预设的夹具，自带账号已是证据齐全的管理员。
func newTimeline(t *testing.T) *timelineFixture {
	f := &timelineFixture{fixture: newFixture(t)}
	// 平台角色改为本企业受保护、启用的 platform:admin，扩展改为启用的预设；目录关联沿用夹具已有的真实关联。
	f.client.Role.UpdateOneID(f.role).SetName("系统管理员").SetCode("platform:admin").SetIsProtected(true).ExecX(f.system())
	f.client.HcmRoleProfile.UpdateOneID(int64(f.role)).SetKind("PRESET").ExecX(f.system())
	f.actor = admin{user: f.user, member: f.member}
	f.join()
	return f
}

// join 为当前账号补齐主凭据、失效版本和与管理员预设的成员角色关系。
func (f *timelineFixture) join() {
	name := f.client.User.GetX(f.system(), f.user).Username
	// 失效版本从首版开始；凭据内容只是随机占位，时段读取只核对凭据有效且与登录名一致。
	f.client.HcmAccountEpoch.Create().SetID(int64(f.user)).ExecX(f.system())
	f.client.UserCredential.Create().SetTenantID(f.tenant).SetUserID(f.user).SetIdentifier(*name).
		SetIdentityType("USERNAME").SetCredentialType("PASSWORD_HASH").SetCredential(rand.Text()).SetIsPrimary(true).SetStatus("ENABLED").ExecX(f.system())
	f.client.MembershipRole.Create().SetTenantID(f.tenant).SetMembershipID(f.member).SetRoleID(f.role).
		SetStatus(membershiprole.StatusActive).ExecX(f.system())
}

// recruit 新建另一名证据齐全的管理员并切换为当前账号，其后的 seed、bindingAt 等工具即为该管理员写入数据。
func (f *timelineFixture) recruit() admin {
	u := f.client.User.Create().SetTenantID(f.tenant).SetUsername(rand.Text()).SetStatus("NORMAL").SaveX(f.system())
	m := f.client.Membership.Create().SetTenantID(f.tenant).SetUserID(u.ID).SetIsPrimary(true).SetStatus("ACTIVE").SaveX(f.system())
	f.user, f.member = u.ID, m.ID
	f.join()
	return admin{user: u.ID, member: m.ID}
}

// use 把当前账号切换为指定管理员，其后的 seed、bindingAt 等工具即为该管理员写入数据。
func (f *timelineFixture) use(a admin) { f.user, f.member = a.user, a.member }

// share 为当前管理员在同一账套上沿用已有的授权修订，只新建分配和成员范围；同一账套的管理规则修订由多名成员共用。
func (f *timelineFixture) share(b *ent.HcmBook, c chain, g *ent.HcmGrant) evidence {
	a := f.assignment(b, c)
	return evidence{assignment: a, grant: g, scope: f.memberScope(b, c, evidence{assignment: a, grant: g})}
}

// timeline 以系统视图在核验时刻读取企业的管理时段。
func (f *timelineFixture) timeline() ([]continuity.Window, error) {
	return adminscope.Timeline(f.system(), f.client, f.tenant, at)
}

// cover 生成一条预期的覆盖区间：范围是账套标识的十进制字符串，账号是平台账号，终点不含。
func (f *timelineFixture) cover(b *ent.HcmBook, a admin, start, end time.Time) continuity.Window {
	return continuity.Window{TenantID: f.tenant, Scope: bookKey(b.ID), UserID: a.user, Start: start, End: end}
}

// sameWindows 逐项比较区间，时刻按绝对时间比较。
func sameWindows(got, want []continuity.Window) bool {
	// 数量不同直接判为不一致。
	if len(got) != len(want) {
		return false
	}
	// 逐项核对身份、范围和起止时刻。
	for i := range want {
		if got[i].TenantID != want[i].TenantID || got[i].Scope != want[i].Scope || got[i].UserID != want[i].UserID ||
			!got[i].Start.Equal(want[i].Start) || !got[i].End.Equal(want[i].End) {
			return false
		}
	}
	return true
}

// hour 返回核验时刻之后 n 小时的时刻。
func hour(n int) time.Time { return at.Add(time.Duration(n) * time.Hour) }

// TestTimelineCurrent 证据齐全的管理员从核验时刻起覆盖到分配、授权和成员范围中最早的失效时刻。
func TestTimelineCurrent(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	f.seed(b, chain{})
	got, err := f.timeline()
	expect(t, err, nil)
	// 起点裁剪到核验时刻，终点不含。
	want := []continuity.Window{f.cover(b, f.actor, at, at.Add(day))}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}

// firstGap 用现有 continuity 判定从核验时刻起第一处无人管理的缺口。
func firstGap(f *timelineFixture, b *ent.HcmBook, got []continuity.Window) (time.Time, bool) {
	return continuity.FirstGap(continuity.Scope{TenantID: f.tenant, Key: bookKey(b.ID)}, at, got)
}

// TestTimelineFutureStart 尚未生效的分配从其生效时刻起算，不用未来生效填补当前。
func TestTimelineFutureStart(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	// 分配两小时后才生效，授权和成员范围已生效。
	f.seed(b, chain{assign: span{from: hour(2)}})
	got, err := f.timeline()
	expect(t, err, nil)
	// 区间从分配生效时刻开始，当前时刻仍是缺口。
	want := []continuity.Window{f.cover(b, f.actor, hour(2), at.Add(day))}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
	if gap, open := firstGap(f, b, got); !open || !gap.Equal(at) {
		t.Fatalf("未来生效被当作当前覆盖，缺口 %v", gap)
	}
}

// TestTimelineSeamless 前一名管理员的覆盖在某一时刻结束后，另一名管理员同刻接续则没有缺口。
func TestTimelineSeamless(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	first := f.actor
	// 原管理员两小时后结束，接替者同刻开始并沿用同一授权修订。
	e := f.seed(b, chain{scope: span{until: hour(2)}})
	next := f.recruit()
	f.share(b, chain{assign: span{from: hour(2)}}, e.grant)
	got, err := f.timeline()
	expect(t, err, nil)
	// 终点不含、起点含，两段在接替时刻首尾相接。
	want := []continuity.Window{f.cover(b, first, at, hour(2)), f.cover(b, next, hour(2), at.Add(day))}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
	// 同刻接续处不是缺口；两段都到次日自然到期，第一处缺口就是共同的自然到期时刻。
	if gap, open := firstGap(f, b, got); !open || !gap.Equal(at.Add(day)) {
		t.Fatalf("同刻接续仍有缺口 %v，预期缺口在自然到期 %v", gap, at.Add(day))
	}
}

// TestTimelineGap 原管理员结束到接替者生效之间留有空档，空档如实保留。
func TestTimelineGap(t *testing.T) {
	f := newTimeline(t)
	b := f.book("ENABLED", "Asia/Shanghai")
	first := f.actor
	// 原管理员两小时后结束，接替者四小时后才生效并沿用同一授权修订。
	e := f.seed(b, chain{scope: span{until: hour(2)}})
	next := f.recruit()
	f.share(b, chain{assign: span{from: hour(4)}}, e.grant)
	got, err := f.timeline()
	expect(t, err, nil)
	// 两段之间空出两小时。
	want := []continuity.Window{f.cover(b, first, at, hour(2)), f.cover(b, next, hour(4), at.Add(day))}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
	// 第一处缺口从原管理员结束时刻开始。
	if gap, open := firstGap(f, b, got); !open || !gap.Equal(hour(2)) {
		t.Fatalf("预约空档未保留，缺口 %v", gap)
	}
}

// mergeCase 是同一账号在同一账套上多份证据的一种衔接方式。
type mergeCase struct {
	name  string    // 用例名
	later bool      // 是否在同一分配上追加结束更晚的成员范围，否则追加首尾相接的分配
	until time.Time // 预期合并后的终点
}

// mergeCases 首尾相接与部分重叠都并成一段连续覆盖。
var mergeCases = []mergeCase{
	{name: "首尾相接", until: at.Add(day)},
	{name: "重叠取晚", later: true, until: hour(3)},
}

// TestTimelineMerged 同一账号在同一账套上相接或重叠的多份证据并成一段连续覆盖。
func TestTimelineMerged(t *testing.T) {
	each(t, mergeCases, func(c mergeCase) string { return c.name }, func(t *testing.T, c mergeCase) {
		f := newTimeline(t)
		b := f.book("ENABLED", "Asia/Shanghai")
		// 原证据两小时后结束。
		e := f.seed(b, chain{scope: span{until: hour(2)}})
		// 按用例追加同一分配上结束更晚的成员范围，或沿用同一授权修订、两小时后开始的分配。
		if c.later {
			f.memberScope(b, chain{scope: span{until: hour(3)}}, e)
		} else {
			f.share(b, chain{assign: span{from: hour(2)}}, e.grant)
		}
		got, err := f.timeline()
		expect(t, err, nil)
		// 同一账号在同一账套上只输出一段，终点取较晚的一份。
		want := []continuity.Window{f.cover(b, f.actor, at, c.until)}
		if !sameWindows(got, want) {
			t.Fatalf("得到 %+v，预期 %+v", got, want)
		}
	})
}

// covering 取指定账号在核验时刻当刻覆盖的区间，按范围索引。
func covering(got []continuity.Window, user uint32) map[string]continuity.Window {
	mine := make(map[string]continuity.Window)
	// 起点含、终点不含。
	for _, w := range got {
		// 只看该账号当刻有效的区间。
		if w.UserID == user && !w.Start.After(at) && w.End.After(at) {
			mine[w.Scope] = w
		}
	}
	return mine
}

// assertActive 核对每名管理员在核验时刻的可管理账套与时段读取一致：覆盖当刻的区间与 Active 的账套一一对应。
func assertActive(t *testing.T, f *timelineFixture, got []continuity.Window, admins ...admin) {
	t.Helper()
	// 逐名管理员对照。
	for _, a := range admins {
		assertActiveUser(t, f, got, a)
	}
}

// assertActiveUser 核对一名管理员的当前覆盖数量与 Active 一致。
func assertActiveUser(t *testing.T, f *timelineFixture, got []continuity.Window, a admin) {
	t.Helper()
	f.use(a)
	books, err := adminscope.Active(f.view(), f.client, f.subject(), at)
	expect(t, err, nil)
	mine, total := covering(got, a.user), currentCount(got, a.user)
	// 条数不等说明同一账套被拆成多段或出现了 Active 没有的账套。
	if total != len(books) {
		t.Fatalf("账号 %d 覆盖当刻 %d 段，Active 可管理 %d 个账套： %+v", a.user, total, len(books), got)
	}
	assertActiveBooks(t, mine, books)
}

// currentCount 统计账号在核验时刻覆盖的区间条数。
func currentCount(got []continuity.Window, user uint32) int {
	total := 0
	// 只数当刻有效的区间。
	for _, w := range got {
		if w.UserID == user && !w.Start.After(at) && w.End.After(at) {
			total++
		}
	}
	return total
}

// assertActiveBooks 核对 Active 的每个账套都有覆盖当刻的区间且终点一致。
func assertActiveBooks(t *testing.T, mine map[string]continuity.Window, books []adminscope.Book) {
	t.Helper()
	// 时段读取与 Active 使用同一套证据。
	for _, b := range books {
		if w, ok := mine[bookKey(b.ID)]; !ok || !w.End.Equal(b.Until) {
			t.Fatalf("账套 %d 得到 %+v，Active 结束 %v", b.ID, mine[bookKey(b.ID)], b.Until)
		}
	}
}

// TestTimelineMatchesActive 核验时刻当刻的覆盖与 Active 逐账套一致：多管理员、多账套、同账套多份证据。
func TestTimelineMatchesActive(t *testing.T) {
	f := newTimeline(t)
	first := f.actor
	x, y := f.book("ENABLED", "Asia/Shanghai"), f.book("ENABLED", "Asia/Shanghai")
	// 甲在甲账套有两条结束不同的成员范围，在乙账套有一条两小时后结束的成员范围。
	e := f.seed(x, chain{scope: span{until: hour(2)}})
	f.memberScope(x, chain{scope: span{until: hour(5)}}, e)
	f.seed(y, chain{scope: span{until: hour(2)}})
	// 乙在甲账套沿用同一授权修订，三小时后结束。
	second := f.recruit()
	f.share(x, chain{scope: span{until: hour(3)}}, e.grant)
	got, err := f.timeline()
	expect(t, err, nil)
	assertActive(t, f, got, first, second)
	// 完整区间：甲账套上甲取较晚的结束时刻，乙三小时后结束；乙账套只有甲。
	want := []continuity.Window{
		f.cover(x, first, at, hour(5)), f.cover(x, second, at, hour(3)), f.cover(y, first, at, hour(2)),
	}
	if !sameWindows(got, want) {
		t.Fatalf("得到 %+v，预期 %+v", got, want)
	}
}

// TestTimelineShape 管理域结构固定：授权、成员范围或账套任一形态未知或偏离都不产生覆盖。
func TestTimelineShape(t *testing.T) {
	each(t, shapeCases, func(c shapeCase) string { return c.name }, func(t *testing.T, c shapeCase) {
		f := newTimeline(t)
		f.seed(f.book("ENABLED", or(c.zone, "Asia/Shanghai")), c.c)
		got, err := f.timeline()
		expect(t, err, nil)
		// 未知形态不能产生覆盖。
		if len(got) != 0 {
			t.Fatalf("未知形态仍产生覆盖 %+v", got)
		}
	})
}

// TestTimelineCatalog 授权引用的权限和菜单必须命中真实、有效且唯一的平台目录。
func TestTimelineCatalog(t *testing.T) {
	each(t, catalogCases, func(c catalogCase) string { return c.name }, func(t *testing.T, c catalogCase) {
		f := newTimeline(t)
		e := f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
		c.broken(f.fixture, e.grant)
		got, err := f.timeline()
		expect(t, err, nil)
		// 目录引用无效的授权不能产生覆盖。
		if len(got) != 0 {
			t.Fatalf("目录引用无效仍产生覆盖 %+v", got)
		}
	})
}

// TestTimelineRelations 权限与菜单之间、本企业预设与权限之间的平台关联任一失效或关系错误都不产生覆盖。
func TestTimelineRelations(t *testing.T) {
	each(t, relationCases, func(c relationCase) string { return c.name }, func(t *testing.T, c relationCase) {
		f := newTimeline(t)
		f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
		c.broken(f.fixture)
		got, err := f.timeline()
		expect(t, err, nil)
		// 平台关联失效或关系错误时没有覆盖。
		if len(got) != 0 {
			t.Fatalf("平台关联失效仍产生覆盖 %+v", got)
		}
	})
}

// presetCase 以一种方式让企业或系统管理员预设不再有效。
type presetCase struct {
	name   string           // 用例名
	broken func(f *fixture) // 破坏方式
}

// presetCases 覆盖角色的保护、状态、删除和编码，扩展的类型、状态和归档，以及企业的状态、到期和删除。
var presetCases = []presetCase{
	{name: "角色未受保护", broken: func(f *fixture) {
		f.client.Role.UpdateOneID(f.role).SetIsProtected(false).ExecX(f.system())
	}},
	{name: "角色已停用", broken: func(f *fixture) {
		f.client.Role.UpdateOneID(f.role).SetStatus(role.StatusOff).ExecX(f.system())
	}},
	{name: "角色已删除", broken: func(f *fixture) {
		f.client.Role.DeleteOneID(f.role).ExecX(f.system())
	}},
	{name: "角色编码不符", broken: func(f *fixture) {
		f.client.Role.UpdateOneID(f.role).SetCode("hcm:custom:" + rand.Text()).ExecX(f.system())
	}},
	{name: "扩展不是预设", broken: func(f *fixture) {
		f.client.HcmRoleProfile.UpdateOneID(int64(f.role)).SetKind("CUSTOM").ExecX(f.system())
	}},
	{name: "扩展已停用", broken: func(f *fixture) {
		f.client.HcmRoleProfile.UpdateOneID(int64(f.role)).SetState("DISABLED").ExecX(f.system())
	}},
	{name: "扩展已归档", broken: func(f *fixture) {
		f.client.HcmRoleProfile.UpdateOneID(int64(f.role)).SetArchivedAt(at).ExecX(f.system())
	}},
	{name: "企业已停用", broken: func(f *fixture) {
		f.client.Tenant.UpdateOneID(f.tenant).SetStatus("OFF").ExecX(f.system())
	}},
	{name: "企业已到期", broken: func(f *fixture) {
		// 到期时刻本身不可用。
		f.client.Tenant.UpdateOneID(f.tenant).SetExpiredAt(at).ExecX(f.system())
	}},
	{name: "企业已删除", broken: func(f *fixture) {
		f.client.Tenant.UpdateOneID(f.tenant).SetDeletedAt(at).ExecX(f.system())
	}},
}

// TestTimelinePreset 管理覆盖只由本企业受保护、启用、未归档的 platform:admin 预设承担，企业须启用、未到期且未删除。
func TestTimelinePreset(t *testing.T) {
	each(t, presetCases, func(c presetCase) string { return c.name }, func(t *testing.T, c presetCase) {
		f := newTimeline(t)
		f.seed(f.book("ENABLED", "Asia/Shanghai"), chain{})
		c.broken(f.fixture)
		got, err := f.timeline()
		expect(t, err, nil)
		// 预设或企业无效时不产生任何覆盖。
		if len(got) != 0 {
			t.Fatalf("预设或企业无效仍产生覆盖 %+v", got)
		}
	})
}
