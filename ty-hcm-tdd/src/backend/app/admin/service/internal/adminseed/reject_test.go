// 受控初始化的拒绝路径：输入、跨企业关联、重复账套和非受控管理身份均不得落库。
package adminseed

import (
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// TestAdminSeedRejectsInvalidInput 缺少批准依据、显式账套码或名称、有效时区和起止时刻时拒绝。
func TestAdminSeedRejectsInvalidInput(t *testing.T) {
	for name, alter := range inputCases() {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			in := f.input()
			alter(&in)
			_, err := f.seed(t, in, true)
			expect(t, err, ErrInvalid)
			// 输入不合法时不得触碰任何表。
			expectEmpty(t, f.residue(t))
			expectGuard(t, f, 1)
		})
	}
}

// TestAdminSeedRejectsCrossTenant 账号、成员或角色任一不属于指定企业时拒绝，不留下写入。
func TestAdminSeedRejectsCrossTenant(t *testing.T) {
	for name, alter := range crossTenantCases() {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			_, err := f.seed(t, alter(t, f), true)
			expect(t, err, ErrForbidden)
			// 所有企业的表都不允许出现写入。
			expectEmpty(t, f.residue(t))
			expectGuard(t, f, 1)
		})
	}
}

// TestAdminSeedRejectsUncontrolledAccount 企业、账号、成员、预设或平台关系任一无效时拒绝。
func TestAdminSeedRejectsUncontrolledAccount(t *testing.T) {
	cases := map[string]func(*testing.T, *fixture){}
	groups := []map[string]func(*testing.T, *fixture){
		tenantCases(), accountCases(), memberCases(), platformRoleCases(), profileCases(), linkStateCases(), linkWindowCases(),
	}
	// 合并各实体的失效场景。
	for _, group := range groups {
		for name, alter := range group {
			cases[name] = alter
		}
	}
	for name, alter := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			alter(t, f)
			_, err := f.seed(t, f.input(), true)
			expect(t, err, ErrForbidden)
			// 身份无效时不得留下写入，也不得推进配置版本。
			expectEmpty(t, f.residue(t))
			expectGuard(t, f, 1)
		})
	}
}

// TestAdminSeedRejectsMissingGuard 企业尚无配置控制行时不能初始化，不得由本包代建。
func TestAdminSeedRejectsMissingGuard(t *testing.T) {
	f := newFixture(t)
	f.client.HcmTenantGuard.DeleteOneID(int64(f.tenant.ID)).ExecX(sysContext(t))
	_, err := f.seed(t, f.input(), true)
	expect(t, err, ErrForbidden)
	// 控制行由预设初始化负责，本包不补建。
	expectEmpty(t, f.residue(t))
	if f.client.HcmTenantGuard.Query().CountX(sysContext(t)) != 0 {
		t.Fatal("越权补建控制行")
	}
}

// TestAdminSeedRejectsSecondBook 企业已有账套时再次初始化必须拒绝，不按首条账套或默认标识接管。
func TestAdminSeedRejectsSecondBook(t *testing.T) {
	f := newFixture(t)
	first, err := f.seed(t, f.input(), true)
	expect(t, err, nil)
	// 第二次换用不同编号、名称和批准依据也不得再建。
	_, err = f.seed(t, f.input(), true)
	expect(t, err, ErrConflict)
	// 原账套、授权和审计保持唯一。
	s := f.load(t, first)
	ctx := sysContext(t)
	if s.book.ID != first || f.client.HcmBook.Query().CountX(ctx) != 1 || f.client.HcmEvent.Query().CountX(ctx) != 1 {
		t.Fatalf("重复初始化后出现多本账套 %d", f.client.HcmBook.Query().CountX(ctx))
	}
	expectGuard(t, f, 2)
}

// TestAdminSeedRejectsExistingBook 企业已有停用账套时同样拒绝，且不新增任何授权。
func TestAdminSeedRejectsExistingBook(t *testing.T) {
	f := newFixture(t)
	ctx := sysContext(t)
	f.client.HcmBook.Create().SetTenantID(int64(f.tenant.ID)).SetCode("OLD").SetName("合成旧账套").
		SetStatus("DISABLED").SetTimeZone("UTC").SaveX(ctx)
	_, err := f.seed(t, f.input(), true)
	expect(t, err, ErrConflict)
	// 除原有账套外不得有任何新写入。
	expectEmpty(t, map[string]int{
		"grant": f.client.HcmGrant.Query().CountX(ctx), "scope": f.client.HcmMemberScope.Query().CountX(ctx),
		"event": f.client.HcmEvent.Query().CountX(ctx), "book": f.client.HcmBook.Query().CountX(ctx) - 1,
	})
	expectGuard(t, f, 1)
}

// missingCases 必填项缺失或标识为零。
func missingCases() map[string]func(*Input) {
	return map[string]func(*Input){
		// 四个标识缺一不可。
		"缺少企业": func(in *Input) { in.TenantID = 0 },
		"缺少账号": func(in *Input) { in.UserID = 0 },
		"缺少成员": func(in *Input) { in.MembershipID = 0 },
		"缺少角色": func(in *Input) { in.RoleID = 0 },
		// 批准依据不能是纯空白。
		"缺少批准依据": func(in *Input) { in.Evidence = " \t " },
		// 账套编号、名称和时区必须显式给出。
		"缺少账套码":  func(in *Input) { in.Code = "" },
		"缺少账套名称": func(in *Input) { in.Name = "　" },
		"缺少时区":   func(in *Input) { in.TimeZone = "" },
		// 起止时刻必须齐全且终点晚于起点。
		"缺少起始时刻":  func(in *Input) { in.From = time.Time{} },
		"缺少失效时刻":  func(in *Input) { in.Until = time.Time{} },
		"失效不晚于起始": func(in *Input) { in.Until = in.From },
	}
}

// boundaryCases 时区、长度和字符不合法。
func boundaryCases() map[string]func(*Input) {
	return map[string]func(*Input){
		// 时区必须是可加载的 IANA 名称。
		"时区不存在":  func(in *Input) { in.TimeZone = "Mars/Olympus_Mons" },
		"时区依赖本机": func(in *Input) { in.TimeZone = "Local" },
		// 长度按字符计。
		"账套码超长":  func(in *Input) { in.Code = strings.Repeat("编", 65) },
		"账套名称超长": func(in *Input) { in.Name = strings.Repeat("名", 121) },
		"批准依据超长": func(in *Input) { in.Evidence = strings.Repeat("据", 501) },
		// 不接受空字符和倒置区间。
		"账套码含空字符":  func(in *Input) { in.Code = "BOOK\x00A" },
		"批准依据含空字符": func(in *Input) { in.Evidence = "批准\x00" },
		"区间倒置":     func(in *Input) { in.Until = in.From.Add(-time.Second) },
	}
}

// inputCases 合并全部不合法输入。
func inputCases() map[string]func(*Input) {
	cases := missingCases()
	// 追加边界场景。
	for name, alter := range boundaryCases() {
		cases[name] = alter
	}
	return cases
}

// crossTenantCases 把输入的账号、成员或角色换成另一企业的对象或不存在的标识。
func crossTenantCases() map[string]func(*testing.T, *fixture) Input {
	cases := otherTenantCases()
	// 追加不存在的对象。
	for name, alter := range missingObjectCases() {
		cases[name] = alter
	}
	return cases
}

// otherTenantCases 输入对象实际属于另一企业。
func otherTenantCases() map[string]func(*testing.T, *fixture) Input {
	return map[string]func(*testing.T, *fixture) Input{
		// 账号、成员和角色整组换成另一企业。
		"账号成员角色均属其他企业": func(t *testing.T, f *fixture) Input {
			in, other := f.input(), prepare(t, f.client)
			in.UserID, in.MembershipID, in.RoleID = other.user.ID, other.member.ID, other.role.ID
			return in
		},
		// 只有成员属于另一企业。
		"成员属其他企业": func(t *testing.T, f *fixture) Input {
			in := f.input()
			in.MembershipID = prepare(t, f.client).member.ID
			return in
		},
		// 只有角色属于另一企业。
		"角色属其他企业": func(t *testing.T, f *fixture) Input {
			in := f.input()
			in.RoleID = prepare(t, f.client).role.ID
			return in
		},
	}
}

// missingObjectCases 账号、成员或角色标识不存在。
func missingObjectCases() map[string]func(*testing.T, *fixture) Input {
	return map[string]func(*testing.T, *fixture) Input{
		// 成员标识不存在。
		"成员不存在": func(t *testing.T, f *fixture) Input { return shifted(f, 0, 1<<20, 0) },
		// 角色标识不存在。
		"角色不存在": func(t *testing.T, f *fixture) Input { return shifted(f, 0, 0, 1<<20) },
		// 账号标识不存在。
		"账号不存在": func(t *testing.T, f *fixture) Input { return shifted(f, 1<<20, 0, 0) },
	}
}

// shifted 返回把账号、成员、角色标识分别加上偏移后的输入，用于构造不存在的对象。
func shifted(f *fixture, user, member, role uint32) Input {
	in := f.input()
	in.UserID, in.MembershipID, in.RoleID = in.UserID+user, in.MembershipID+member, in.RoleID+role
	return in
}

// tenantCases 企业未启用或已删除。
func tenantCases() map[string]func(*testing.T, *fixture) {
	return map[string]func(*testing.T, *fixture){
		// 企业状态为关闭。
		"企业停用": func(t *testing.T, f *fixture) {
			f.client.Tenant.UpdateOneID(f.tenant.ID).SetStatus(tenant.StatusOff).SaveX(sysContext(t))
		},
		// 企业软删除。
		"企业已删除": func(t *testing.T, f *fixture) {
			f.client.Tenant.UpdateOneID(f.tenant.ID).SetDeletedAt(time.Now()).SaveX(sysContext(t))
		},
	}
}

// accountCases 账号停用、删除或缺少失效版本。
func accountCases() map[string]func(*testing.T, *fixture) {
	return map[string]func(*testing.T, *fixture){
		// 账号状态为停用。
		"账号停用": func(t *testing.T, f *fixture) {
			f.client.User.UpdateOneID(f.user.ID).SetStatus(user.StatusDisabled).SaveX(sysContext(t))
		},
		// 账号软删除。
		"账号已删除": func(t *testing.T, f *fixture) {
			f.client.User.UpdateOneID(f.user.ID).SetDeletedAt(time.Now()).SaveX(sysContext(t))
		},
		// 账号没有失效版本行。
		"账号失效版本缺失": func(t *testing.T, f *fixture) {
			f.client.HcmAccountEpoch.DeleteOneID(int64(f.user.ID)).ExecX(sysContext(t))
		},
	}
}

// memberCases 成员停用、删除、未生效或已到期。
func memberCases() map[string]func(*testing.T, *fixture) {
	return map[string]func(*testing.T, *fixture){
		// 成员状态为停用。
		"成员停用": func(t *testing.T, f *fixture) {
			f.client.Membership.UpdateOneID(f.member.ID).SetStatus("DISABLED").SaveX(sysContext(t))
		},
		// 成员软删除。
		"成员已删除": func(t *testing.T, f *fixture) {
			f.client.Membership.UpdateOneID(f.member.ID).SetDeletedAt(time.Now()).SaveX(sysContext(t))
		},
		// 生效时间在未来。
		"成员未生效": func(t *testing.T, f *fixture) {
			f.client.Membership.UpdateOneID(f.member.ID).SetStartAt(time.Now().Add(time.Hour)).SaveX(sysContext(t))
		},
		// 失效时间已过。
		"成员已到期": func(t *testing.T, f *fixture) {
			f.client.Membership.UpdateOneID(f.member.ID).SetEndAt(time.Now().Add(-time.Hour)).SaveX(sysContext(t))
		},
	}
}

// platformRoleCases 平台角色本身不受保护、未启用、已删除、编码或类型不符。
func platformRoleCases() map[string]func(*testing.T, *fixture) {
	change := func(f *fixture) *ent.RoleUpdateOne { return f.client.Role.UpdateOneID(f.role.ID) }
	return map[string]func(*testing.T, *fixture){
		// 受保护标记被清除。
		"角色不受保护": func(t *testing.T, f *fixture) { change(f).SetIsProtected(false).SaveX(sysContext(t)) },
		// 平台状态为关闭。
		"角色已停用": func(t *testing.T, f *fixture) { change(f).SetStatus(role.StatusOff).SaveX(sysContext(t)) },
		// 平台软删除。
		"角色已删除": func(t *testing.T, f *fixture) { change(f).SetDeletedAt(time.Now()).SaveX(sysContext(t)) },
		// 编码不再是 platform:admin，禁止按角色名称放行。
		"角色编码被改": func(t *testing.T, f *fixture) { change(f).SetCode("hcm:hr").SaveX(sysContext(t)) },
		// 不是租户内角色。
		"角色不是企业角色": func(t *testing.T, f *fixture) { change(f).SetType(role.TypeSystem).SaveX(sysContext(t)) },
	}
}

// profileCases 角色扩展不是本企业启用的 PRESET。
func profileCases() map[string]func(*testing.T, *fixture) {
	change := func(f *fixture) *ent.HcmRoleProfileUpdateOne {
		return f.client.HcmRoleProfile.UpdateOneID(int64(f.role.ID))
	}
	return map[string]func(*testing.T, *fixture){
		// 预设被停用。
		"预设扩展停用": func(t *testing.T, f *fixture) { change(f).SetState("DISABLED").ExecX(sysContext(t)) },
		// 预设被改成自定义类型。
		"预设扩展改为自定义": func(t *testing.T, f *fixture) { change(f).SetKind("CUSTOM").ExecX(sysContext(t)) },
		// 扩展行不存在。
		"预设扩展缺失": func(t *testing.T, f *fixture) {
			f.client.HcmRoleProfile.DeleteOneID(int64(f.role.ID)).ExecX(sysContext(t))
		},
		// 扩展被挪到其他企业。
		"预设扩展属其他企业": func(t *testing.T, f *fixture) {
			other := prepare(t, f.client)
			change(f).SetTenantID(int64(other.tenant.ID)).SetNameKey("移出").ExecX(sysContext(t))
		},
	}
}

// linkStateCases 成员与管理员角色的平台关系缺失、停用或已删除。
func linkStateCases() map[string]func(*testing.T, *fixture) {
	return map[string]func(*testing.T, *fixture){
		// 关系被物理删除。
		"平台关系缺失": func(t *testing.T, f *fixture) {
			f.client.MembershipRole.Delete().Where(membershiprole.RoleID(f.role.ID)).ExecX(sysContext(t))
		},
		// 关系状态为停用。
		"平台关系停用": func(t *testing.T, f *fixture) {
			memberRoleLink(f).SetStatus(membershiprole.StatusDisabled).SaveX(sysContext(t))
		},
		// 关系软删除。
		"平台关系已删除": func(t *testing.T, f *fixture) {
			memberRoleLink(f).SetDeletedAt(time.Now()).SaveX(sysContext(t))
		},
	}
}

// linkWindowCases 平台关系未生效、已到期，或指向了其他成员。
func linkWindowCases() map[string]func(*testing.T, *fixture) {
	return map[string]func(*testing.T, *fixture){
		// 生效时间在未来。
		"平台关系未生效": func(t *testing.T, f *fixture) {
			memberRoleLink(f).SetStartAt(time.Now().Add(time.Hour)).SaveX(sysContext(t))
		},
		// 失效时间已过。
		"平台关系已到期": func(t *testing.T, f *fixture) {
			memberRoleLink(f).SetEndAt(time.Now().Add(-time.Hour)).SaveX(sysContext(t))
		},
		// 关系挂在同企业的另一名成员上。
		"平台关系指向其他成员": func(t *testing.T, f *fixture) { linkOtherMember(t, f) },
	}
}

// memberRoleLink 指向成员与管理员角色之间的平台关系。
func memberRoleLink(f *fixture) *ent.MembershipRoleUpdate {
	return f.client.MembershipRole.Update().Where(membershiprole.RoleID(f.role.ID))
}

// linkOtherMember 在同企业另建一名成员，并把管理员角色的平台关系改指向该成员。
func linkOtherMember(t *testing.T, f *fixture) {
	t.Helper()
	ctx := sysContext(t)
	u := f.client.User.Create().SetTenantID(f.tenant.ID).SetUsername(rand.Text()).SetStatus("NORMAL").SaveX(ctx)
	m := f.client.Membership.Create().SetTenantID(f.tenant.ID).SetUserID(u.ID).SetIsPrimary(true).
		SetStatus("ACTIVE").SaveX(ctx)
	memberRoleLink(f).SetMembershipID(m.ID).SaveX(ctx)
}
