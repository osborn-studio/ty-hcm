// 新建账号的成功路径：账号、主凭据、失效版本和主成员可按新账号回读，且没有任何角色和业务权限。
package accountwrite

import (
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestAccountCreate 新建后返回数据库分配的账号标识，四类身份记录齐全且不带角色或业务授权。
func TestAccountCreate(t *testing.T) {
	c := newClient(t)
	tenant := newTenant(t, c)
	in := createInput(t, tenant)
	id, err := apply(t, c, in, true)
	expect(t, err, nil)
	// 标识由数据库分配，不取输入或默认值。
	if id == 0 {
		t.Fatal("未返回新账号标识")
	}
	checkAccount(t, c, tenant, in, id)
	checkCredential(t, c, tenant, in, id)
	checkMember(t, c, tenant, id)
	checkNoAccess(t, c, id)
	// 新建账号不得顺带新建企业。
	if n := c.Tenant.Query().CountX(sysContext(t)); n != 1 {
		t.Fatalf("企业共 %d 个", n)
	}
}

// checkAccount 账号属于指定企业，登录名和姓名取自显式输入，状态正常且未删除。
func checkAccount(t *testing.T, c *ent.Client, tenant *ent.Tenant, in Input, id uint32) {
	t.Helper()
	u, err := c.User.Get(sysContext(t), id)
	expect(t, err, nil)
	// 用户名必须原样保存，不能被去空白或改写。
	if u.TenantID == nil || *u.TenantID != tenant.ID || u.Username == nil || *u.Username != in.Username ||
		u.Realname == nil || *u.Realname != in.Realname || u.Status == nil || *u.Status != user.StatusNormal || u.DeletedAt != nil {
		t.Fatalf("账号错误 %+v", u)
	}
	// 失效版本从 1 开始，尚未失效。
	if e := epoch(t, c, id); e.Version != 1 || e.InvalidatedAt != nil {
		t.Fatalf("失效版本错误 %+v", e)
	}
}

// checkCredential 只有一条企业内的用户名口令主凭据，启用且保存传入的散列原文。
func checkCredential(t *testing.T, c *ent.Client, tenant *ent.Tenant, in Input, id uint32) {
	t.Helper()
	rows, err := c.UserCredential.Query().Where(usercredential.TenantID(tenant.ID), usercredential.UserID(id)).All(sysContext(t))
	expect(t, err, nil)
	// 主凭据恰好一条。
	if len(rows) != 1 {
		t.Fatalf("凭据共 %d 条", len(rows))
	}
	k := rows[0]
	// 标识等于登录名，类型为用户名口令散列。
	if k.Identifier == nil || *k.Identifier != in.Username || k.IdentityType == nil || *k.IdentityType != usercredential.IdentityTypeUsername ||
		k.CredentialType == nil || *k.CredentialType != usercredential.CredentialTypePasswordHash {
		t.Fatalf("凭据类型错误 %+v", k)
	}
	// 为主凭据、启用，散列不得被改写。
	if k.IsPrimary == nil || !*k.IsPrimary || k.Status == nil || *k.Status != usercredential.StatusEnabled ||
		k.Credential == nil || *k.Credential != in.PasswordHash {
		t.Fatalf("主凭据错误 %+v", k)
	}
}

// checkMember 账号在该企业只有一条有效的主成员，自办理时刻起生效且没有截止。
func checkMember(t *testing.T, c *ent.Client, tenant *ent.Tenant, id uint32) *ent.Membership {
	t.Helper()
	rows, err := c.Membership.Query().Where(membership.TenantID(tenant.ID), membership.UserID(id)).All(sysContext(t))
	expect(t, err, nil)
	// 成员恰好一条。
	if len(rows) != 1 {
		t.Fatalf("成员共 %d 条", len(rows))
	}
	m := rows[0]
	// 主成员、有效、自办理时刻起。
	if m.IsPrimary == nil || !*m.IsPrimary || m.Status == nil || *m.Status != membership.StatusActive ||
		m.DeletedAt != nil || m.StartAt == nil || !m.StartAt.Equal(at) || m.EndAt != nil {
		t.Fatalf("成员错误 %+v", m)
	}
	return m
}

// checkNoAccess 新成员没有任何平台角色关系、角色分配和成员范围。
func checkNoAccess(t *testing.T, c *ent.Client, id uint32) {
	t.Helper()
	ctx := sysContext(t)
	m := c.Membership.Query().Where(membership.UserID(id)).OnlyX(ctx)
	// 三类授权数据都必须为零。
	if a, _ := c.MembershipRole.Query().Where(membershiprole.MembershipID(m.ID)).Count(ctx); a != 0 {
		t.Fatalf("平台角色关系共 %d 条", a)
	}
	if a := c.HcmAssignment.Query().Where(hcmassignment.MembershipID(int64(m.ID))).CountX(ctx); a != 0 {
		t.Fatalf("角色分配共 %d 条", a)
	}
	if a := c.HcmMemberScope.Query().CountX(ctx); a != 0 {
		t.Fatalf("成员范围共 %d 条", a)
	}
}

// TestAccountCreateRejectsInput 新建输入不合法时拒绝，且不留任何写入。
func TestAccountCreateRejectsInput(t *testing.T) {
	c := newClient(t)
	tenant := newTenant(t, c)
	before := snapshot(t, c)
	runCreateInvalid(t, c, tenant, createInvalidTextCases())
	runCreateInvalid(t, c, tenant, createInvalidFieldCases())
	// 所有被拒绝的办理都没有留下写入。
	expectSame(t, before, snapshot(t, c))
}

// createInvalidTextCases 覆盖登录名、姓名、散列和办理时刻。
func createInvalidTextCases() map[string]func(*Input) {
	return map[string]func(*Input){
		"缺少办理时刻":        func(in *Input) { in.At = time.Time{} },
		"登录名为空":         func(in *Input) { in.Username = "" },
		"登录名含首尾空白":      func(in *Input) { in.Username = " " + in.Username },
		"登录名超过 128 字节":  func(in *Input) { in.Username = strings.Repeat("a", 129) },
		"姓名为空白":         func(in *Input) { in.Realname = "  " },
		"姓名 65 字符":      func(in *Input) { in.Realname = strings.Repeat("名", 65) },
		"姓名超过 255 字符":   func(in *Input) { in.Realname = strings.Repeat("名", 256) },
		"姓名含空字符":        func(in *Input) { in.Realname = "合成\u0000账号" },
		"散列为空":          func(in *Input) { in.PasswordHash = "" },
		"散列被截断":         func(in *Input) { in.PasswordHash = in.PasswordHash[:59] },
		"散列前缀不是 BCrypt": func(in *Input) { in.PasswordHash = "$1a$" + in.PasswordHash[4:] },
		"散列成本越界":        func(in *Input) { in.PasswordHash = "$2a$99$" + in.PasswordHash[7:] },
		"散列含非法字符":       func(in *Input) { in.PasswordHash = in.PasswordHash[:59] + "*" },
	}
}

// createInvalidFieldCases 覆盖新建时不得指定的标识、版本和人员字段。
func createInvalidFieldCases() map[string]func(*Input) {
	return map[string]func(*Input){
		"新建指定账号标识": func(in *Input) { in.UserID = 7 },
		"新建指定成员标识": func(in *Input) { in.MembershipID = 7 },
		"新建指定期望版本": func(in *Input) { in.ExpectedVersion = 3 },
		"新建携带人员键":  func(in *Input) { in.PersonKey = "synthetic-person" },
		"新建携带核验记录": func(in *Input) { in.EvidenceRef = "synthetic-evidence" },
		"缺少企业":     func(in *Input) { in.TenantID = 0 },
		"未知动作":     func(in *Input) { in.Action = "RESET" },
	}
}

// runCreateInvalid 逐项执行非法新建并保留原错误断言。
func runCreateInvalid(t *testing.T, c *ent.Client, tenant *ent.Tenant, cases map[string]func(*Input)) {
	t.Helper()
	for name, breakInput := range cases {
		t.Run(name, func(t *testing.T) {
			in := createInput(t, tenant)
			breakInput(&in)
			_, err := apply(t, c, in, true)
			expect(t, err, ErrInvalid)
		})
	}
}

// duplicateCase 描述一种登录名占用情况。
type duplicateCase struct {
	name string // 已占用的登录名
	want error  // 预期结果
}

// TestAccountCreateRejectsDuplicateLogin 登录名已被任何企业的未删除账号占用时拒绝新建。
func TestAccountCreateRejectsDuplicateLogin(t *testing.T) {
	c := newClient(t)
	a, b := newTenant(t, c), newTenant(t, c)
	local := newSubject(t, c, a, user.StatusNormal)
	foreign := newSubject(t, c, b, user.StatusDisabled)
	closed := newSubject(t, c, b, user.StatusNormal)
	c.User.UpdateOneID(closed.user.ID).SetDeletedAt(at).ExecX(sysContext(t))
	cases := duplicateCases(local, foreign, closed)
	before := snapshot(t, c)
	runDuplicateConflicts(t, c, a, cases)
	expectSame(t, before, snapshot(t, c))
	// 已删除账号不再占用登录名，可在其他企业正常新建。
	in := createInput(t, a)
	in.Username = *closed.user.Username
	id, err := apply(t, c, in, true)
	expect(t, err, nil)
	checkAccount(t, c, a, in, id)
}

// duplicateCases 保留本企业、跨企业和已删除账号三组原始断言。
func duplicateCases(local, foreign, closed subject) map[string]duplicateCase {
	return map[string]duplicateCase{
		"本企业已有同名账号":    {*local.user.Username, ErrConflict},
		"其他企业的停用账号仍占用": {*foreign.user.Username, ErrConflict},
		"已删除账号不再占用":    {*closed.user.Username, nil},
	}
}

// runDuplicateConflicts 逐项验证未删除账号的全局登录名占用。
func runDuplicateConflicts(t *testing.T, c *ent.Client, tenant *ent.Tenant, cases map[string]duplicateCase) {
	t.Helper()
	for name, k := range cases {
		if k.want == nil {
			continue
		}
		t.Run(name, func(t *testing.T) {
			in := createInput(t, tenant)
			in.Username = k.name
			_, err := apply(t, c, in, true)
			expect(t, err, k.want)
		})
	}
}

// TestAccountCreateChecksView 视图企业与输入企业不一致时拒绝，一致的成员视图照常办理。
func TestAccountCreateChecksView(t *testing.T) {
	c := newClient(t)
	a, b := newTenant(t, c), newTenant(t, c)
	before := snapshot(t, c)
	// 操作者的成员视图在乙企业，却要在甲企业新建。
	ctx := viewer.WithMember(t.Context(), 1, b.ID)
	_, err := applyIn(t, c, ctx, createInput(t, a), true)
	expect(t, err, ErrForbidden)
	expectSame(t, before, snapshot(t, c))
	// 视图与输入同为甲企业时正常办理。
	in := createInput(t, a)
	id, err := applyIn(t, c, viewer.WithMember(t.Context(), 1, a.ID), in, true)
	expect(t, err, nil)
	checkAccount(t, c, a, in, id)
}

// TestAccountCreateDuplicateUnderMemberView 成员视图只能看到本企业，判重仍须覆盖其他企业。
func TestAccountCreateDuplicateUnderMemberView(t *testing.T) {
	c := newClient(t)
	a, b := newTenant(t, c), newTenant(t, c)
	foreign := newSubject(t, c, b, user.StatusNormal)
	in := createInput(t, a)
	in.Username = *foreign.user.Username
	before := snapshot(t, c)
	_, err := applyIn(t, c, viewer.WithMember(t.Context(), 1, a.ID), in, true)
	expect(t, err, ErrConflict)
	expectSame(t, before, snapshot(t, c))
}

// TestAccountCreateRejectsUnavailableTenant 企业不存在、未启用、已到期或已删除时不新建账号，也不代建企业。
func TestAccountCreateRejectsUnavailableTenant(t *testing.T) {
	c := newClient(t)
	on := newTenant(t, c)
	off := newTenant(t, c)
	expired := newTenant(t, c)
	deleted := newTenant(t, c)
	c.Tenant.UpdateOneID(off.ID).SetStatus(tenant.StatusOff).ExecX(sysContext(t))
	c.Tenant.UpdateOneID(expired.ID).SetExpiredAt(at).ExecX(sysContext(t))
	c.Tenant.UpdateOneID(deleted.ID).SetDeletedAt(at).ExecX(sysContext(t))
	cases := map[string]uint32{"企业不存在": 99999, "企业未启用": off.ID, "企业已到期": expired.ID, "企业已删除": deleted.ID}
	before := snapshot(t, c)
	for name, tid := range cases {
		t.Run(name, func(t *testing.T) {
			in := createInput(t, on)
			in.TenantID = tid
			_, err := apply(t, c, in, true)
			expect(t, err, ErrForbidden)
		})
	}
	expectSame(t, before, snapshot(t, c))
}

// TestAccountCreateRejectsMissingTx 未提供调用方事务时按输入不合法拒绝。
func TestAccountCreateRejectsMissingTx(t *testing.T) {
	c := newClient(t)
	tenant := newTenant(t, c)
	before := snapshot(t, c)
	_, err := Apply(sysContext(t), nil, createInput(t, tenant))
	expect(t, err, ErrInvalid)
	expectSame(t, before, snapshot(t, c))
}
