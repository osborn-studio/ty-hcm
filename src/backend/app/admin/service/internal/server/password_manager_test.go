// 系统管理员的密码不能由另一位管理员一个人重置。被拒绝时，对方的密码、登录和手里的凭据都不变。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/pkg/entgo/viewer"
)

// passwordReadPath 查能不能重置的路径。
const passwordReadPath = "enterprise-users/password-reset/read"

// refusedAdmin 对方也是系统管理员时的状态码和原因码。
var refusedAdmin = []any{409, "PASSWORD_RESET_ADMIN"}

// promote 用正式的用户编辑接口把这名员工设为系统管理员，from 为空就是马上开始。
func (f *passwordBook) promote(t *testing.T, from string) {
	t.Helper()
	in := editExisting(t, f.fixture, float64(f.user))
	in["administrator"] = object{"action": "ADD", "from": from, "until": managerState(t, f.fixture, 0)["gapAt"]}
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
}

// refused 发一次凭据，返回状态码和原因码。
func (f *passwordBook) refused() []any {
	return reasonOf(activationRaw24(f.fixture, passwordIssuePath, object{"userId": f.user}))
}

// resettable 页面看到的能不能重置和原因码。
func (f *passwordBook) resettable(t *testing.T) []any {
	t.Helper()
	out := f.call(t, passwordReadPath, object{"userId": f.user}, 200)
	return []any{out["allowed"], out["reason"]}
}

// duty 开关这名员工和系统管理员角色的关系，管理分配不动。
func (f *passwordBook) duty(t *testing.T, status membershiprole.Status) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	member := db.Membership.Query().Where(membership.UserID(f.user), membership.IsPrimary(true)).OnlyIDX(ctx)
	id := db.Role.Query().Where(role.Code("platform:admin"), role.TenantID(1)).OnlyIDX(ctx)
	n := db.MembershipRole.Update().Where(membershiprole.MembershipID(member), membershiprole.RoleID(id)).SetStatus(status).SaveX(ctx)
	require.Equal(t, 1, n)
}

// TestPasswordResetAdmin 管理员甲给管理员乙发凭据被拒绝，乙原来的登录和密码照旧可用，也没有留下记录。
func TestPasswordResetAdmin(t *testing.T) {
	f := withPassword(t)
	require.Equal(t, []any{true, ""}, f.resettable(t))
	f.promote(t, "")
	held := f.enter(t, f.login)
	before := f.rights(t)
	require.Equal(t, refusedAdmin, f.refused())
	require.Equal(t, []any{false, "PASSWORD_RESET_ADMIN"}, f.resettable(t))
	// 账号代次、授权和记录都没有变。
	require.Equal(t, before, f.rights(t))
	require.Equal(t, []int{0, 0, 0}, f.counts(t))
	f.as(held).call(t, "me", nil, 200)
	f.enter(t, f.login)
	// 反过来也一样，乙也不能重置甲。
	first := uint32(f.call(t, "me", nil, 200)["id"].(float64))
	require.Equal(t, refusedAdmin, reasonOf(activationRaw24(f.as(held), passwordIssuePath, object{"userId": first})))
	f.call(t, "me", nil, 200)
}

// TestPasswordResetFutureAdmin 已经定好以后当管理员的人，现在也不能由一个人重置。
func TestPasswordResetFutureAdmin(t *testing.T) {
	f := withPassword(t)
	f.promote(t, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	require.Equal(t, refusedAdmin, f.refused())
	f.enter(t, f.login)
	require.Equal(t, []int{0, 0, 0}, f.counts(t))
}

// TestPasswordResetAdminTicket 手里有凭据、还没设好密码的管理员也算管理员。拒绝以后，原来那张凭据照样能用。
func TestPasswordResetAdminTicket(t *testing.T) {
	f := withPassword(t)
	f.promote(t, "")
	f.duty(t, membershiprole.StatusDisabled)
	ticket := f.issue(t)
	f.duty(t, membershiprole.StatusActive)
	require.Equal(t, refusedAdmin, f.refused())
	require.Equal(t, []int{0, 1, 0}, f.counts(t))
	f.redeem(t, ticket)
	f.enter(t, f.login)
}

// TestPasswordResetRead 页面只看服务器的判断：停用和自己给原因码，没有权限和看不到的账号照样被拒绝，查看不留记录。
func TestPasswordResetRead(t *testing.T) {
	f := withPassword(t)
	before := f.rights(t)
	require.Equal(t, []any{true, ""}, f.resettable(t))
	require.Equal(t, before, f.rights(t))
	self := f.call(t, "me", nil, 200)["id"]
	out := f.call(t, passwordReadPath, object{"userId": self}, 200)
	require.Equal(t, []any{false, "PASSWORD_RESET_SELF"}, []any{out["allowed"], out["reason"]})
	// 与发凭据同样的权限。
	require.Equal(t, []any{403, "ACCOUNT_FORBIDDEN"}, reasonOf(activationRaw24(f.as(f.enter(t, f.login)), passwordReadPath, object{"userId": self})))
	require.Equal(t, []any{404, "ACCOUNT_NOT_FOUND"}, reasonOf(activationRaw24(f.fixture, passwordReadPath, object{"userId": 999999})))
	f.as("").call(t, passwordReadPath, object{"userId": f.user}, 401)
	editorAction(t, f.fixture, float64(f.user), "DISABLE")
	require.Equal(t, []any{false, "PASSWORD_RESET_DISABLED"}, f.resettable(t))
	require.Equal(t, []int{0, 0, 0}, f.counts(t))
}
