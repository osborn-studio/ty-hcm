// 管理员查看和解绑、激活流程以及待入职单与飞书绑定并存，全部走真实 HTTP 和 PostgreSQL。
package server_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/feishu"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestFeishuAdminUnbind 管理员看到状态、填写原因后解绑，来自飞书的登录马上退出，口令登录不受影响。
func TestFeishuAdminUnbind(t *testing.T) {
	f := withFeishu(t, templateFixture(t))
	id, login := bindEditor(t, f.fixture)
	require.Equal(t, object{"linked": false, "linkId": 0.0, "linkedAt": ""}, f.call(t, feishuReadPath, object{"userId": id}, 200))
	openID := openIDFor()
	held, byPassword := f.bound(t, openID, login), f.as("").call(t, "login", login, 200)["access_token"]
	view := f.call(t, feishuReadPath, object{"userId": id}, 200)
	require.Equal(t, true, view["linked"])
	require.NotEmpty(t, view["linkedAt"])
	before := f.rights(t)
	refuseRemoval(t, f, id, view["linkId"])
	// 前面的拒绝没有影响登录，正式解绑后才退出。
	f.as(held).call(t, "me", nil, 200)
	out := f.call(t, feishuRemovePath, object{"userId": id, "linkId": view["linkId"], "reason": " 本人更换飞书账号 "}, 200)
	require.Equal(t, false, out["linked"])
	f.as(held).call(t, "me", nil, 401)
	f.as(byPassword).call(t, "me", nil, 200)
	require.Equal(t, before, f.rights(t))
	checkAdminRecord(t, f, openID)
	// 已经没有绑定时说明状态，本人可以重新绑定。
	f.call(t, feishuRemovePath, object{"userId": id, "linkId": view["linkId"], "reason": "换号"}, 409)
	f.bound(t, openID, login)
}

// refuseRemoval 不填原因、原因过长、没有指明绑定和绑定已变化都不解绑。
func refuseRemoval(t *testing.T, f *feishuBook, id, link any) {
	t.Helper()
	for _, reason := range []string{"", " \n\t", strings.Repeat("字", 501)} {
		out := f.call(t, feishuRemovePath, object{"userId": id, "linkId": link, "reason": reason}, 400)
		require.Equal(t, "FEISHU_REASON_REQUIRED", out["reason"])
	}
	f.call(t, feishuRemovePath, object{"userId": id, "reason": "换号"}, 400)
	require.Equal(t, "FEISHU_LINK_CHANGED", f.call(t, feishuRemovePath, object{"userId": id, "linkId": 999999, "reason": "换号"}, 409)["reason"])
}

// checkAdminRecord 业务记录写明办理人、账套和原因，飞书编号只有摘要。
func checkAdminRecord(t *testing.T, f *feishuBook, openID string) {
	t.Helper()
	events := f.events(t, feishu.ActionUnbindAdmin)
	require.Len(t, events, 1)
	require.NotNil(t, events[0].BookID)
	require.NotContains(t, events[0].ActorKey, "visitor")
	text := string(events[0].Details)
	require.Contains(t, text, `"本人更换飞书账号"`)
	require.Contains(t, text, feishu.Digest(openID))
	require.NotContains(t, text, openID)
}

// TestFeishuAdminForbidden 没有用户管理权限的人不能查看也不能解绑，看不到的账号按不存在处理。
func TestFeishuAdminForbidden(t *testing.T) {
	f := withFeishu(t, templateFixture(t))
	id, login := bindEditor(t, f.fixture)
	f.bound(t, openIDFor(), login)
	link := f.call(t, feishuReadPath, object{"userId": id}, 200)["linkId"]
	other, _ := f.member(t, "hr_a")
	token := f.as("").call(t, "login", other, 200)["access_token"]
	// 普通成员和被解绑的本人都没有管理权限，不填原因时同样只看到无权限。
	for _, held := range []any{token, f.as("").call(t, "login", login, 200)["access_token"]} {
		require.Equal(t, "ACCOUNT_FORBIDDEN", f.as(held).call(t, feishuReadPath, object{"userId": id}, 403)["reason"])
		for _, reason := range []string{"换号", ""} {
			out := f.as(held).call(t, feishuRemovePath, object{"userId": id, "linkId": link, "reason": reason}, 403)
			require.Equal(t, "ACCOUNT_FORBIDDEN", out["reason"])
		}
	}
	f.as("").call(t, feishuRemovePath, object{"userId": id, "linkId": link, "reason": "换号"}, 401)
	f.call(t, feishuReadPath, object{"userId": 999999}, 404)
	f.call(t, feishuReadPath, object{}, 400)
	require.Len(t, f.links(t), 1)
	require.Empty(t, f.events(t, feishu.ActionUnbindAdmin))
}

// TestFeishuAdminDirectoryRole 角色里有用户查看和维护、但没有共同管理资格的人，与现有用户管理一样被拒绝。
func TestFeishuAdminDirectoryRole(t *testing.T) {
	f, ctx := withFeishu(t, templateFixture(t)), viewer.NewSystemViewerContext(t.Context())
	id, login := bindEditor(t, f.fixture)
	f.bound(t, openIDFor(), login)
	link := f.call(t, feishuReadPath, object{"userId": id}, 200)["linkId"]
	other, otherID := f.member(t, "hr_a")
	row, _, _ := activationRole24(t, f.db.Client, true)
	member := f.db.Client.Membership.Query().Where(membership.UserID(otherID), membership.IsPrimary(true)).OnlyX(ctx)
	f.db.Client.MembershipRole.Create().SetTenantID(*member.TenantID).SetMembershipID(member.ID).SetRoleID(row.ID).
		SetStatus(membershiprole.StatusActive).SetIsPrimary(false).ExecX(ctx)
	// 先确认现有用户管理也拒绝这个人，两处标准相同。
	held := f.as(f.as("").call(t, "login", other, 200)["access_token"])
	held.call(t, fmt.Sprint(editorPath, "?userId=", id), nil, 403)
	held.call(t, feishuReadPath, object{"userId": id}, 403)
	held.call(t, feishuRemovePath, object{"userId": id, "linkId": link, "reason": "换号"}, 403)
	require.Len(t, f.links(t), 1)
}

// TestFeishuAdminDisabled 没有开启飞书登录时，管理接口同样拒绝。
func TestFeishuAdminDisabled(t *testing.T) {
	f := enterpriseFixture(t)
	for _, path := range []string{feishuReadPath, feishuRemovePath, feishuBindPath, feishuUnbindPath} {
		require.Equal(t, "FEISHU_DISABLED", f.call(t, path, object{"userId": 1}, 403)["reason"], path)
	}
}

// TestFeishuPendingEntry 待入职账号已有旧应用的绑定时仍能正常激活；绑定和解绑后，入职单、代次和专用限制都不变。
func TestFeishuPendingEntry(t *testing.T) {
	x := startFormal0037(t)
	joiner := pendingActivation24(t, x, "joiner_f").user
	f := withFeishu(t, x.fixture)
	oldLink(t, f, joiner)
	login := activateJoiner(t, f, joiner)
	before, entry := f.rights(t), entryBody(t, f, joiner)
	plain := f.as("").call(t, "login", login, 200)["access_token"]
	held := f.bound(t, openIDFor(), login)
	// 两种登录看到同一份入职单，管理接口的结果也相同。
	for _, path := range []string{selfRead0037Path, feishuReadPath, "enterprise-personnel-entry/list"} {
		wantCode, want := activationRaw24(f.as(plain), path, entry)
		code, out := activationRaw24(f.as(held), path, entry)
		require.Equal(t, wantCode, code, path)
		require.Equal(t, want["reason"], out["reason"], path)
		require.Equal(t, want["caseId"], out["caseId"], path)
	}
	require.Equal(t, []any{200, before}, []any{readEntry(f, held, entry), f.rights(t)})
	// 解绑不推进代次，口令登录仍能打开入职单；新旧应用的绑定一并解除。
	require.Equal(t, 200, unbindCode(f, held, login["password"]))
	require.Equal(t, []int{401, 200}, []int{readEntry(f, held, entry), readEntry(f, plain, entry)})
	require.Equal(t, before, f.rights(t))
	require.Equal(t, []int{0, 1}, []int{len(f.links(t)), len(f.events(t, feishu.ActionUnbindSelf))})
}

// activateJoiner 当面激活并设口令。激活按主凭据找口令，不会把飞书绑定当成口令记录。
func activateJoiner(t *testing.T, f *feishuBook, joiner uint32) object {
	t.Helper()
	no, token := issue24(t, f.fixture, joiner, "first")
	secret := encoded24(t, f.fixture, "Jx7!mQ2#pL9a")
	f.call(t, activationConsumePath, object{"issueNo": no, "token": token, "password": secret, "requestId": "use-1"}, 200)
	require.Equal(t, no, f.call(t, activationResultPath, object{"userId": joiner}, 200)["issueNo"])
	return object{"username": "joiner_f", "password": secret, "grant_type": "password"}
}

// oldLink 写入同一账号在另一个飞书应用下的绑定，列与正式绑定相同。
func oldLink(t *testing.T, f *feishuBook, userID uint32) {
	t.Helper()
	ctx, id := viewer.NewSystemViewerContext(t.Context()), openIDFor()
	tenant := f.db.Client.User.GetX(ctx, userID).TenantID
	f.db.Client.UserCredential.Create().SetTenantID(*tenant).SetUserID(userID).SetIdentityType("ENTERPRISE_SSO").SetCredentialType("SSO_TOKEN").
		SetProvider("feishu-000000000000").SetProviderAccountID(id).SetIdentifier(id).SetIsPrimary(false).SetStatus("ENABLED").ExecX(ctx)
}

// entryBody 本人入职单的读取内容。
func entryBody(t *testing.T, f *feishuBook, userID uint32) object {
	t.Helper()
	// 激活会换一条新的入口，旧入口保留为失效。
	row := f.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.UserID(int64(userID)), hcmperentryaccess.StateNEQ("INVALID")).
		OnlyX(viewer.NewSystemViewerContext(t.Context()))
	return object{"caseId": strconv.FormatInt(row.CaseID, 10)}
}

// readEntry 本人打开自己的入职单，只返回状态码。
func readEntry(f *feishuBook, token any, body object) int {
	code, _ := activationRaw24(f.as(token), selfRead0037Path, body)
	return code
}

// unbindCode 用指定令牌本人解绑，只返回状态码。
func unbindCode(f *feishuBook, token any, password any) int {
	code, _ := activationRaw24(f.as(token), feishuUnbindPath, object{"password": password})
	return code
}
