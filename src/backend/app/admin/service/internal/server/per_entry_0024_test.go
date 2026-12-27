// 真实登录令牌只能看本人单号和访问状态，普通请求无法借用专号。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	m "go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/pkg/entgo/viewer"
)

// entryAccount24 为本人账号核定一张单，保留既有平台登录过程。
func entryAccount24(t *testing.T, dedicated bool) (*fixture, *ent.HcmPerEntryAccess) {
	t.Helper()
	a := rosterFixture(t)
	a.reader.call(t, draftPath+"create", draftCreate(), 200)
	f, id, login := a.fixture, a.account, a.checker.login
	c, ctx := f.db.Client, viewer.NewSystemViewerContext(t.Context())
	user := uint32(id.(float64))
	binding := c.HcmPersonBinding.Query().Where(b.UserID(int64(user))).OnlyIDX(ctx)
	member := c.Membership.Query().Where(m.UserID(user), m.IsPrimary(true)).OnlyIDX(ctx)
	book := c.HcmBook.Query().OnlyX(ctx)
	row := c.HcmCase.Query().OnlyX(ctx)
	epoch := c.HcmAccountEpoch.GetX(ctx, int64(user))
	access := c.HcmPerEntryAccess.Create().SetTenantID(book.TenantID).SetBookID(book.ID).SetUserID(int64(user)).SetMemberID(int64(member)).
		SetBindingID(binding).SetCaseID(row.ID).SetEpoch(epoch.Version).SetRegistrationID(13).SetState("WRITABLE").SetDedicated(dedicated).SaveX(ctx)
	return perLoginHTTP(t, f, login), access
}

// TestPER0024HTTP 列表只返回本人允许投影，匿名、越权、取消、换绑均按当前身份处理。
func TestPER0024HTTP(t *testing.T) {
	f, e := entryAccount24(t, true)
	query := object{"page": 1, "pageSize": 20}
	got := f.call(t, "enterprise-personnel-entry/list", query, 200)
	expected := object{"caseId": fmt.Sprint(e.CaseID), "accessState": "WRITABLE"}
	require.Equal(t, []any{expected}, got["items"])
	require.Equal(t, "1", got["total"])
	f.call(t, "enterprise-personnel-entry/list", object{"page": 1, "pageSize": 101}, 400)
	f.call(t, "enterprise-personnel-entry/list", object{"page": 1, "pageSize": 2, "userId": 1}, 400)
	f.call(t, perCapabilitiesPath, nil, 401)
	checkEntryStatus24(t, f, e)
	// 会话丢失时无权访问列表。
	f.token = ""
	f.call(t, "enterprise-personnel-entry/list", query, 401)
}

// checkEntryStatus24 取消只给状态，失效或不存在的原单均不可见。
func checkEntryStatus24(t *testing.T, f *fixture, e *ent.HcmPerEntryAccess) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	const route = "enterprise-personnel-entry/status"
	key := object{"caseId": fmt.Sprint(e.CaseID)}
	require.Equal(t, "WRITABLE", f.call(t, route, key, 200)["accessState"])
	f.call(t, route, object{"caseId": fmt.Sprint(e.CaseID + 1)}, 404)
	f.call(t, route, object{"caseId": float64(e.CaseID)}, 400)
	f.db.Client.HcmPerEntryAccess.UpdateOne(e).SetState("CANCELLED").SetExpiresAt(time.Now().Add(time.Hour)).ExecX(ctx)
	require.Equal(t, object{"caseId": key["caseId"], "accessState": "CANCELLED"}, f.call(t, route, key, 200))
	f.db.Client.HcmPersonBinding.UpdateOneID(*e.BindingID).SetEndedAt(time.Now()).ExecX(ctx)
	f.call(t, route, key, 401)
}

// TestPER0024ActiveHTTP 在职者通过原会话看自己的单据，保留普通入口。
func TestPER0024ActiveHTTP(t *testing.T) {
	f, e := entryAccount24(t, false)
	f.call(t, "enterprise-personnel-entry/status", object{"caseId": fmt.Sprint(e.CaseID)}, 200)
	f.call(t, "routes", nil, 200)
}
