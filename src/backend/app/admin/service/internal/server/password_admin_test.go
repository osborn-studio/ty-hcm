// 谁能给谁重置：沿用用户管理的权限和范围，停用、离职、其他企业和自己都不行。
package server_test

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/password"
	// 其他企业的账号用正式开户的写入方法建立。
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPasswordResetForbidden 普通成员、本人和只有用户维护权限的人都被拒绝。看不到的账号按不存在处理。
func TestPasswordResetForbidden(t *testing.T) {
	f := withPassword(t)
	other, otherID := f.member(t, "hr_a")
	body := object{"userId": f.user}
	refused := []any{403, "ACCOUNT_FORBIDDEN"}
	require.Equal(t, refused, reasonOf(activationRaw24(f.as(f.enter(t, other)), passwordIssuePath, body)))
	require.Equal(t, refused, reasonOf(activationRaw24(f.as(f.enter(t, f.login)), passwordIssuePath, body)))
	// 角色里有用户查看和维护，但没有共同管理资格，与现有用户管理一样被拒绝。
	grantDirectory(t, f, otherID)
	require.Equal(t, refused, reasonOf(activationRaw24(f.as(f.enter(t, other)), passwordIssuePath, body)))
	f.as("").call(t, passwordIssuePath, body, 401)
	require.Equal(t, []any{404, "ACCOUNT_NOT_FOUND"}, reasonOf(activationRaw24(f.fixture, passwordIssuePath, object{"userId": 999999})))
	require.Equal(t, []any{400, "PASSWORD_INVALID"}, reasonOf(activationRaw24(f.fixture, passwordIssuePath, object{})))
	// 管理员自己用旧密码改，不能给自己发凭据。
	self := f.db.Client.User.Query().Where(user.Username("operator")).OnlyIDX(viewer.NewSystemViewerContext(t.Context()))
	require.Equal(t, []any{409, "PASSWORD_RESET_SELF"}, reasonOf(activationRaw24(f.fixture, passwordIssuePath, object{"userId": self})))
	f.enter(t, f.login)
	f.call(t, "me", nil, 200)
	require.Equal(t, []int{0, 0, 0}, f.counts(t))
}

// grantDirectory 给普通成员一个只含用户查看和维护的角色。
func grantDirectory(t *testing.T, f *passwordBook, id uint32) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row, _, _ := activationRole24(t, f.db.Client, true)
	member := f.db.Client.Membership.Query().Where(membership.UserID(id), membership.IsPrimary(true)).OnlyX(ctx)
	f.db.Client.MembershipRole.Create().SetTenantID(*member.TenantID).SetMembershipID(member.ID).SetRoleID(row.ID).
		SetStatus(membershiprole.StatusActive).SetIsPrimary(false).ExecX(ctx)
}

// TestPasswordResetState 停用的账号不能重置。发凭据后停用再启用，凭据作废，要重新发。
func TestPasswordResetState(t *testing.T) {
	f := withPassword(t)
	ticket := f.issue(t)
	editorAction(t, f.fixture, float64(f.user), "DISABLE")
	require.Equal(t, []any{409, "PASSWORD_RESET_DISABLED"}, reasonOf(activationRaw24(f.fixture, passwordIssuePath, object{"userId": f.user})))
	require.Equal(t, []any{403, "PASSWORD_RESET_INVALID"}, reasonOf(f.use(f.login["username"], ticket, f.sealed(t))))
	editorAction(t, f.fixture, float64(f.user), "ENABLE")
	require.Equal(t, []any{403, "PASSWORD_RESET_INVALID"}, reasonOf(f.use(f.login["username"], ticket, f.sealed(t))))
	f.as("").call(t, "login", f.login, 401)
	f.redeem(t, f.issue(t))
	f.enter(t, f.login)
	require.Equal(t, []int{0, 2, 1}, f.counts(t))
}

// TestPasswordResetOtherTenant 其他企业的账号按不存在处理，它的登录不变。
func TestPasswordResetOtherTenant(t *testing.T) {
	f := withPassword(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	tenant := db.Tenant.Create().SetCode("other8").SetName("其他企业").SetStatus("ON").SaveX(ctx)
	db.HcmTenantGuard.Create().SetID(int64(tenant.ID)).ExecX(ctx)
	hash, err := password.NewBCryptCrypto().Encrypt(rand.Text())
	require.NoError(t, err)
	tx, err := db.Tx(ctx)
	require.NoError(t, err)
	// 与正式开户用同一个写入方法。
	_, err = accountwrite.Apply(ctx, tx, accountwrite.Input{TenantID: tenant.ID, Action: "CREATE", Username: "foreign_8",
		Realname: "合成外部", PasswordHash: hash, At: time.Now().UTC()})
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	id := db.User.Query().Where(user.Username("foreign_8")).OnlyIDX(ctx)
	before := f.rights(t)
	require.Equal(t, []any{404, "ACCOUNT_NOT_FOUND"}, reasonOf(activationRaw24(f.fixture, passwordIssuePath, object{"userId": id})))
	require.Equal(t, before, f.rights(t))
	require.Equal(t, []int{0, 0, 0}, f.counts(t))
}

// TestPasswordResetSameName 登录只认正常使用的账号。别处留着同名的停用账号或旧密码记录时，平时能登录的人也要能用凭据。
func TestPasswordResetSameName(t *testing.T) {
	f := withPassword(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	tenant := db.Tenant.Create().SetCode("other9").SetName("其他企业").SetStatus("ON").SaveX(ctx)
	name := f.login["username"].(string)
	old := db.User.Create().SetTenantID(tenant.ID).SetUsername(name).SetRealname("合成外部").SetStatus("DISABLED").SaveX(ctx)
	row := db.UserCredential.Create().SetTenantID(tenant.ID).SetUserID(old.ID).SetIdentityType("USERNAME").SetIdentifier(name).
		SetCredentialType("PASSWORD_HASH").SetCredential("old").SetStatus("ENABLED").SaveX(ctx)
	// 本人原来能登录，重置后也能。
	f.enter(t, f.login)
	f.redeem(t, f.issue(t))
	f.enter(t, f.login)
	// 别处那条记录没有动过。
	require.Equal(t, "old", *db.UserCredential.GetX(ctx, row.ID).Credential)
}

// TestPasswordResetTogether 同一凭据同时用只成功一次，能登录的就是成功的那个密码。
func TestPasswordResetTogether(t *testing.T) {
	f := withPassword(t)
	for round := range 4 {
		ticket, next := f.issue(t), []string{f.sealed(t), f.sealed(t)}
		codes, _ := race(func() (int, object) { return f.use(f.login["username"], ticket, next[0]) },
			func() (int, object) { return f.use(f.login["username"], ticket, next[1]) })
		require.ElementsMatch(t, []int{200, 403}, codes)
		// 找出成功的是哪一个。
		won := 0
		if codes[1] == 200 {
			won = 1
		}
		f.as("").call(t, "login", f.with(next[1-won]), 401)
		f.enter(t, f.with(next[won]))
		require.Equal(t, []int{0, round + 1, round + 1}, f.counts(t))
	}
}

// TestPasswordIssueTogether 两个窗口同时发，只有最后一张能用。
func TestPasswordIssueTogether(t *testing.T) {
	f := withPassword(t)
	tickets := make([]any, 2)
	send := func(n int) func() (int, object) {
		return func() (int, object) {
			code, out := activationRaw24(f.fixture, passwordIssuePath, object{"userId": f.user})
			tickets[n] = out["credential"]
			return code, out
		}
	}
	codes, _ := race(send(0), send(1))
	require.Equal(t, []int{200, 200}, codes)
	// 两张各试一次，恰好一张成功。
	got := []int{}
	for _, ticket := range tickets {
		got = append(got, first(f.use(f.login["username"], ticket, f.sealed(t))))
	}
	require.ElementsMatch(t, []int{200, 403}, got)
	require.Equal(t, []int{0, 2, 1}, f.counts(t))
}

// TestPasswordChangeDuringReset 发凭据以后，本人拿着旧登录和旧密码也改不了。
func TestPasswordChangeDuringReset(t *testing.T) {
	f := withPassword(t)
	held := f.enter(t, f.login)
	ticket := f.issue(t)
	code, _ := f.change(held, f.login["password"], f.sealed(t))
	require.Equal(t, 401, code)
	f.redeem(t, ticket)
	// 设好以后本人可以照常改，改密码会让没用过的凭据作废。
	spare := f.issue(t)
	require.NotEqual(t, ticket, spare)
	require.Equal(t, 403, first(f.use(f.login["username"], rand.Text(), f.sealed(t))))
	f.redeem(t, spare)
	require.Equal(t, []int{0, 2, 2}, f.counts(t))
}
