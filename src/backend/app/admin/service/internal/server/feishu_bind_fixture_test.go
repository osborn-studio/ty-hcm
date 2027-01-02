// 绑定和解绑用例共用的真实 PostgreSQL 企业、模拟飞书和账号状态快照。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	// 模拟飞书只在测试中替换传输层。
	"go-wind-admin/app/admin/service/internal/feishu"
	"go-wind-admin/app/admin/service/internal/feishu/feishutest"
	"go-wind-admin/pkg/entgo/viewer"
)

// 飞书接口路径。
const (
	feishuBindPath   = "feishu/bind"
	feishuUnbindPath = "feishu/unbind"
	feishuReadPath   = "enterprise-users/feishu/read"
	feishuRemovePath = "enterprise-users/feishu/unbind"
)

// feishuBook 已开启飞书登录的真实企业，令牌为管理员。
type feishuBook struct {
	*fixture
	remote *feishutest.Server // 模拟飞书。
}

// withFeishu 在已有企业上开启飞书登录。
func withFeishu(t *testing.T, f *fixture) *feishuBook {
	t.Helper()
	tenant := f.db.Client.Tenant.Query().OnlyIDX(viewer.NewSystemViewerContext(t.Context()))
	b := &feishuBook{fixture: f, remote: feishutest.New(t)}
	f.platform.Feishu = feishu.New(f.db.Client, feishu.Config{AppID: feishutest.AppID, Secret: feishu.Secret(b.remote.Secret),
		TenantKey: feishutest.TenantKey, TenantID: tenant, PublicURL: feishutest.PublicURL}, b.remote)
	return b
}

// member 建立没有用户管理权限的普通账号，返回登录内容和编号。
func (f *feishuBook) member(t *testing.T, name string) (object, uint32) {
	t.Helper()
	secret := rand.Text()
	nonAdmin24(t, f.fixture, name, secret)
	id := f.db.Client.User.Query().Where(user.Username(name)).OnlyIDX(viewer.NewSystemViewerContext(t.Context()))
	return object{"username": name, "password": encoded24(t, f.fixture, secret), "grant_type": "password"}, id
}

// as 换成另一份令牌发请求。
func (f *feishuBook) as(token any) *fixture {
	other := *f.fixture
	other.token, _ = token.(string)
	return &other
}

// open 以客户端方式从飞书进入，返回状态码和内容。
func (f *feishuBook) open(t *testing.T, openID string) (int, object) {
	t.Helper()
	visitor := f.as("")
	_, begun := activationRaw24(visitor, "feishu/begin", object{"mode": "CLIENT"})
	code := f.remote.Issue(feishutest.Person{OpenID: openID, TenantKey: feishutest.TenantKey, Name: "示例甲"})
	return activationRaw24(visitor, "feishu/login", object{"code": code, "state": begun["state"]})
}

// ticket 没有绑定的飞书身份取得绑定页凭据。
func (f *feishuBook) ticket(t *testing.T, openID string) any {
	t.Helper()
	code, out := f.open(t, openID)
	require.Equal(t, 200, code, out)
	require.Equal(t, "BIND_REQUIRED", out["outcome"])
	return out["bindPage"].(object)["ticket"]
}

// bind 提交绑定，登录内容与口令登录相同。
func (f *feishuBook) bind(ticket any, login object) (int, object) {
	return activationRaw24(f.as(""), feishuBindPath, object{"ticket": ticket, "username": login["username"], "password": login["password"]})
}

// bound 完成一次首次绑定并返回访问令牌。
func (f *feishuBook) bound(t *testing.T, openID string, login object) any {
	t.Helper()
	code, out := f.bind(f.ticket(t, openID), login)
	require.Equal(t, 200, code, out)
	require.Equal(t, "SIGNED_IN", out["outcome"])
	return out["tokens"].(object)["access_token"]
}

// links 当前有效的飞书绑定。
func (f *feishuBook) links(t *testing.T) []*ent.UserCredential {
	t.Helper()
	return f.db.Client.UserCredential.Query().Where(usercredential.ProviderHasPrefix("feishu-"), usercredential.StatusEQ(usercredential.StatusEnabled)).
		AllX(viewer.NewSystemViewerContext(t.Context()))
}

// events 指定动作的业务记录，并核对每条都关联同一结果的命令。
func (f *feishuBook) events(t *testing.T, action string) []*ent.HcmEvent {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := f.db.Client.HcmEvent.Query().Where(hcmevent.EventCode(action)).Order(ent.Asc(hcmevent.FieldID)).AllX(ctx)
	for _, row := range rows {
		cmd := f.db.Client.HcmCommand.GetX(ctx, *row.CommandID)
		require.Equal(t, []string{action, row.Outcome, row.ActorKey, row.ObjectKey}, []string{cmd.ActionCode, cmd.Outcome, cmd.ActorKey, cmd.ObjectKey})
	}
	// 没有只写了一半的命令。
	require.Equal(t, len(rows), f.db.Client.HcmCommand.Query().Where(hcmcommand.ActionCode(action)).CountX(ctx))
	return rows
}

// rights 账号、代次、成员、角色、范围、人员关联和待入职单的全部内容，用来证明绑定不改变它们。
func (f *feishuBook) rights(t *testing.T) string {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	raw, err := json.Marshal([]any{
		db.User.Query().Order(ent.Asc("id")).AllX(ctx), db.HcmAccountEpoch.Query().Order(ent.Asc(hcmaccountepoch.FieldID)).AllX(ctx),
		db.Membership.Query().Order(ent.Asc("id")).AllX(ctx), db.MembershipRole.Query().Order(ent.Asc("id")).AllX(ctx),
		// 管理范围和业务分配。
		db.HcmAssignment.Query().Order(ent.Asc("id")).AllX(ctx), db.HcmGrant.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmTenantGuard.Query().Order(ent.Asc(hcmtenantguard.FieldID)).AllX(ctx), db.HcmPersonBinding.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmPerEntryAccess.Query().Order(ent.Asc("id")).AllX(ctx),
	})
	require.NoError(t, err)
	return string(raw)
}

// profile 指定令牌看到的本人资料和权限码。
func (f *feishuBook) profile(t *testing.T, token any) []object {
	t.Helper()
	return []object{f.as(token).call(t, "me", nil, 200), f.as(token).call(t, "perm-codes", nil, 200)}
}

// openIDFor 每个用例独立的合成飞书编号。
func openIDFor() string { return "ou_" + rand.Text() }
