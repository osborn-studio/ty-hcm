// 解除入职专用前后的登录、续期、停用再启用和权限对照，以及从发单到授权的完整流程。
package server_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPEREntryConvertFlow 从发单、激活、填写、审批、报到到正式入职全程走真实接口，授权后重新登录能进入名册。
func TestPEREntryConvertFlow(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	e2eFillSelf(t, &e)
	e2eContinueToEmployment(t, &e)
	old := e2eGuest(e.x.fixture)
	old.token = e.token
	// 办完入职还没有授权时，只能看我的入职和我的资料。
	closedEntry(t, old)
	old.call(t, perCapabilitiesPath, nil, 401)
	require.Equal(t, true, old.call(t, myProfilePath, nil, 200)["linked"])
	perDirect(t, e.x.fixture, float64(e.userID), "roster")
	own := e2eGuest(e.x.fixture)
	own.token = e2eLogin(t, e.x.fixture, e.login, e2ePassword)
	// 业务能力只有本次授予的一店名册。
	checkPERProjection(t, own.call(t, perCapabilitiesPath, nil, 200), "roster")
	require.Len(t, own.call(t, "books", nil, 200)["items"], 1)
	retiredEntry(t, old)
	e2eCheckEntry(t, e.x.fixture, &e2eCase{caseID: e.caseID, token: own.token})
	require.Equal(t, true, own.call(t, myProfilePath, nil, 200)["linked"])
}

// TestPEREntryConvertRefresh 解除前的续期凭据不能换出新登录，口令登录不受影响。
func TestPEREntryConvertRefresh(t *testing.T) {
	c := newConvertCase(t)
	guest := e2eGuest(c.fixture)
	old := guest.call(t, "login", c.login, 200)
	id := c.holdRole(t, c.request(t, "a"))
	c.second.call(t, holdRoot+"/approve", c.approval(id), 200)
	guest.call(t, "refresh-token", object{"grant_type": "refresh_token", "refresh_token": old["refresh_token"]}, 401)
	guest.token, _ = old["access_token"].(string)
	// 入职单详情走单独的读取入口，同样要失效。
	guest.call(t, "enterprise-personnel-entry/status", object{"caseId": c.caseKey()}, 401)
	storeMember{c.user, c.opened(t, guest)}.expect(t, c.roleID, "view/a")
}

// caseKey 入口对应的原单号，接口按文本传递。
func (c *convertCase) caseKey() string { return fmt.Sprint(c.access.CaseID) }

// TestPEREntryConvertFeishu 飞书登录与口令登录结果相同：核准前只能看入职单，核准后旧登录失效，重新进入即为普通登录。
func TestPEREntryConvertFeishu(t *testing.T) {
	c := newConvertCase(t)
	b, open := withFeishu(t, c.fixture), openIDFor()
	old := b.as(b.bound(t, open, c.login))
	closedEntry(t, old)
	id := c.holdRole(t, c.request(t, "a"))
	closedEntry(t, old)
	c.second.call(t, holdRoot+"/approve", c.approval(id), 200)
	secret := c.opened(t, old)
	// 重新用飞书进入，得到的登录与口令登录看到的内容相同。
	code, out := b.open(t, open)
	require.Equal(t, 200, code, out)
	require.Equal(t, "SIGNED_IN", out["outcome"])
	token := out["tokens"].(object)["access_token"]
	storeMember{c.user, b.as(token)}.expect(t, c.roleID, "view/a")
	require.Equal(t, b.profile(t, secret.token), b.profile(t, token))
}

// TestPEREntryConvertDisabled 停用的账号不能核准授权，也不会解除。停用再启用后代次已变，原标记和原入职单都不再有效。
func TestPEREntryConvertDisabled(t *testing.T) {
	c := newConvertCase(t)
	old, id := c.worker(t), c.holdRole(t, c.request(t, "a"))
	before := c.grantRows(t)
	editorAction(t, c.fixture, float64(c.user), "DISABLE")
	c.second.call(t, holdRoot+"/approve", c.approval(id), 403)
	require.Equal(t, before, c.grantRows(t))
	require.True(t, c.dedicated(t))
	require.Empty(t, c.converted(t))
	editorAction(t, c.fixture, float64(c.user), "ENABLE")
	retiredEntry(t, old)
	// 表里的标记没有改，但代次不符，登录按普通账号处理，没有授权也没有入职单。
	own := c.worker(t)
	require.True(t, c.dedicated(t))
	require.Less(t, c.access.Epoch, sourceActor(t, c.fixture, c.user).Epoch)
	require.Empty(t, own.call(t, "books", nil, 200)["items"])
	require.Empty(t, own.call(t, entryListPath, object{"page": 1, "pageSize": 20}, 200)["items"])
	// 此后授权生效时已经没有标记需要解除，也不补写记录。
	c.second.call(t, holdRoot+"/approve", c.approval(c.holdRole(t, c.request(t, "a"))), 200)
	require.Empty(t, c.converted(t))
	storeMember{c.user, c.worker(t)}.expect(t, c.roleID, "view/a")
}

// TestPEREntryConvertOnly 解除后的全部读取与从未带过标记、只有同一授权的人逐条相同，撤回授权后回到没有授权的状态。
func TestPEREntryConvertOnly(t *testing.T) {
	h := newHoldCase(t)
	doc := h.order(t, entryOrder{subject: "m2", company: "co1", stage: "APPLIED"})
	h.hire(t, holdWork{person: "m2", company: "co1", from: -1})
	plain := h.readings(t)
	c := &convertCase{holdCase: h, doc: doc, access: h.enter(t, doc, "WRITABLE")}
	c.second.call(t, holdRoot+"/approve", c.approval(c.holdRole(t, c.request(t, "a"))), 200)
	after := c.readings(t)
	plain.changed(t, after, "本人 me", "本人 "+allocationMine, "个人范围")
	// 删掉入口后就是从未经系统入职的普通账号。
	ctx := viewer.NewSystemViewerContext(t.Context())
	c.db.Client.HcmPerEntryAccess.DeleteOneID(c.access.ID).ExecX(ctx)
	after.same(t, c.readings(t))
	c.access = c.enterAgain(t)
	c.save(t, c.user)
	end := c.readings(t)
	for name := range plain {
		if strings.HasPrefix(name, "本人 ") || name == "个人范围" || name == "还有谁能管理" {
			require.Equal(t, plain[name], end[name], name)
		}
	}
}

// enterAgain 还原解除后的入口，只有专用标记为否，登记沿用原来的一份。
func (c *convertCase) enterAgain(t *testing.T) *ent.HcmPerEntryAccess {
	t.Helper()
	a := c.access
	return c.db.Client.HcmPerEntryAccess.Create().SetTenantID(a.TenantID).SetBookID(a.BookID).SetCaseID(a.CaseID).SetRegistrationID(a.RegistrationID).
		SetUserID(a.UserID).SetMemberID(a.MemberID).SetBindingID(*a.BindingID).SetEpoch(a.Epoch).SetDedicated(false).
		SetState(a.State).SaveX(viewer.NewSystemViewerContext(t.Context()))
}

// TestPEREntryConvertScheduled 预约的授权在核准时解除，到开始时刻前没有账套，也看不到任何业务范围。
func TestPEREntryConvertScheduled(t *testing.T) {
	c := newConvertCase(t)
	old, in := c.worker(t), c.request(t, "a")
	in["from"] = time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339)
	c.second.call(t, holdRoot+"/approve", c.approval(c.holdRole(t, in)), 200)
	own := c.opened(t, old)
	require.Empty(t, own.call(t, "books", nil, 200)["items"])
	own.call(t, allocationMine, nil, 403)
}

// TestPEREntryConvertCancelled 同一账号名下已取消的入口一并解除，否则仍会被当作入职专用；到期任务照常收单，不停用账号。
func TestPEREntryConvertCancelled(t *testing.T) {
	c := newConvertCase(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), c.db.Client
	other := c.enter(t, c.order(t, entryOrder{subject: "m2", company: "co2", stage: "CANCELLED"}), "WRITABLE")
	k := data.EntryExpiry{Tenant: uint32(other.TenantID), User: c.user, Epoch: other.Epoch, Access: other.ID, Version: other.Version,
		Command: db.HcmCommand.Query().Where(hcmcommand.BookID(other.BookID)).FirstIDX(ctx), At: time.Now().UTC()}
	c.inTx(t, func(tx *ent.Tx) error { return data.CancelEntry(ctx, tx, k) })
	cancelled := db.HcmPerEntryAccess.GetX(ctx, other.ID)
	old := c.worker(t)
	c.second.call(t, holdRoot+"/approve", c.approval(c.holdRole(t, c.request(t, "a"))), 200)
	own := c.opened(t, old)
	got := db.HcmPerEntryAccess.GetX(ctx, other.ID)
	// 到期任务按原版本核对入口，解除时不能推进。
	require.Equal(t, []any{false, "CANCELLED", cancelled.Version}, []any{got.Dedicated, got.State, got.Version})
	task := db.HcmPerDelivery.Query().Where(hcmperdelivery.Kind("ENTRY_EXPIRY")).OnlyX(ctx)
	c.inTx(t, func(tx *ent.Tx) error { return data.RunEntryExpiry(ctx, tx, task, task.NextAt) })
	require.Equal(t, "INVALID", db.HcmPerEntryAccess.GetX(ctx, other.ID).State)
	storeMember{c.user, own}.expect(t, c.roleID, "view/a")
}

// inTx 在一个事务内执行并提交，失败时立即停止用例。
func (c *convertCase) inTx(t *testing.T, run func(*ent.Tx) error) {
	t.Helper()
	tx, err := c.db.Client.Tx(viewer.NewSystemViewerContext(t.Context()))
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	require.NoError(t, run(tx))
	require.NoError(t, tx.Commit())
}
