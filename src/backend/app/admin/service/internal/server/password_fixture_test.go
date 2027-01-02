// 改密码和当面重置用例共用的请求写法，底座沿用飞书用例的真实企业和 PostgreSQL。
package server_test

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/pkg/entgo/viewer"
)

// 三个接口的路径。
const (
	passwordChangePath = "password/change"
	passwordUsePath    = "password/reset"
	passwordIssuePath  = "enterprise-users/password-reset/issue"
)

// 业务记录的动作名。
const (
	passwordChanged = "PASSWORD_CHANGE"
	passwordIssued  = "PASSWORD_RESET_ISSUE"
	passwordUsed    = "PASSWORD_RESET_USE"
)

// passwordBook 已开启飞书登录的真实企业，令牌为管理员，另有一名普通员工。
type passwordBook struct {
	*feishuBook
	user  uint32 // 员工的账号编号
	login object // 员工现在的登录内容
}

// withPassword 员工走真实的用户编辑接口建立。
func withPassword(t *testing.T) *passwordBook {
	t.Helper()
	f := withFeishu(t, templateFixture(t))
	id, login := bindEditor(t, f.fixture)
	return &passwordBook{feishuBook: f, user: uint32(id.(float64)), login: login}
}

// sealed 随机生成一个合格的新密码，返回传输密文。
func (f *passwordBook) sealed(t *testing.T) string {
	t.Helper()
	return encoded24(t, f.fixture, rand.Text())
}

// with 同一个人换成另一个密码的登录内容。
func (f *passwordBook) with(secret any) object {
	return object{"username": f.login["username"], "password": secret, "grant_type": "password"}
}

// enter 用密码登录，返回访问令牌。
func (f *passwordBook) enter(t *testing.T, login object) any {
	t.Helper()
	return f.as("").call(t, "login", login, 200)["access_token"]
}

// change 本人改密码，返回状态码和内容。
func (f *passwordBook) change(token, old, next any) (int, object) {
	return activationRaw24(f.as(token), passwordChangePath, object{"oldPassword": old, "newPassword": next})
}

// stayAdmin 延长测试管理员的资格，盖过离职用例拨到的后天中午。原来只到两天后的此刻，上午跑到那时已经到期。
func (f *passwordBook) stayAdmin(t *testing.T) {
	t.Helper()
	ctx, db, end := viewer.NewSystemViewerContext(t.Context()), f.db.Client, time.Now().UTC().AddDate(0, 0, 5)
	// 资格由分配、角色上限和成员范围三段共同决定，要一起延长。
	admin := db.HcmGrant.Query().Where(hcmgrant.RuleKey("hcm:platform:manage")).OnlyX(ctx).RoleID
	ensure(t, db.HcmAssignment.Update().Where(hcmassignment.RoleID(admin)).SetValidUntil(end).Exec(ctx))
	ensure(t, db.HcmGrant.Update().Where(hcmgrant.RoleID(admin)).SetValidUntil(end).Exec(ctx))
	ensure(t, db.HcmMemberScope.Update().Where(hcmmemberscope.RoleID(admin)).SetValidUntil(end).SetDateTo(end.Truncate(24*time.Hour)).Exec(ctx))
}

// issue 管理员给这名员工发凭据。
func (f *passwordBook) issue(t *testing.T) string {
	t.Helper()
	out := f.call(t, passwordIssuePath, object{"userId": f.user}, 200)
	require.Equal(t, f.login["username"], out["username"])
	require.NotEmpty(t, out["expiresAt"])
	return out["credential"].(string)
}

// use 不带登录，用登录名和凭据设新密码。
func (f *passwordBook) use(name, credential, next any) (int, object) {
	return activationRaw24(f.as(""), passwordUsePath, object{"username": name, "credential": credential, "newPassword": next})
}

// redeem 本人用凭据设好新密码，并更新手里的登录内容。
func (f *passwordBook) redeem(t *testing.T, credential string) {
	t.Helper()
	next := f.sealed(t)
	code, out := f.use(f.login["username"], credential, next)
	require.Equal(t, 200, code, out)
	f.login = f.with(next)
}

// reopened 绑定没有动，飞书里再打开就是已登录。
func (f *passwordBook) reopened(t *testing.T, openID string) {
	t.Helper()
	code, out := f.open(t, openID)
	require.Equal(t, []any{200, "SIGNED_IN", 1}, []any{code, out["outcome"], len(f.links(t))})
}

// epoch 员工现在的账号代次。
func (f *passwordBook) epoch(t *testing.T) int64 {
	t.Helper()
	return f.db.Client.HcmAccountEpoch.GetX(viewer.NewSystemViewerContext(t.Context()), int64(f.user)).Version
}

// counts 三种业务记录各有几条。
func (f *passwordBook) counts(t *testing.T) []int {
	t.Helper()
	return []int{len(f.events(t, passwordChanged)), len(f.events(t, passwordIssued)), len(f.events(t, passwordUsed))}
}

// reasonOf 一次请求的状态码和原因码。
func reasonOf(code int, out object) []any { return []any{code, out["reason"]} }
