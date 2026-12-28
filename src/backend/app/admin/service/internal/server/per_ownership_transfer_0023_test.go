// 真实登录交回原单，使用独立的历史人员和平台绑定，不借用经办人账号。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// original23 目录已核实的历史账号未获人事办理权，关联的历史档案不带在职工作。
func original23(t *testing.T, x *formal0037) (uint32, object) {
	t.Helper()
	registerPerson(t, "former")
	in := editorInput(t, x.fixture)
	in["personKey"] = "former"
	data := in["directory"].(object)["data"].(object)
	data["username"] = "former23"
	x.call(t, editorPath+"/preview", in, 200)
	x.call(t, editorPath+"/apply", in, 200)
	db, ctx := x.db.Client, x.ctx
	u := db.User.Query().Where(user.Username("former23")).OnlyX(ctx)
	// 借用合成开立修订作为历史档案来源，不建立工作。
	source := db.HcmPerPerson.Query().FirstX(ctx)
	db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(x.book.ID).SetRevisionID(source.RevisionID).SetPersonKey("former").
		SetPersonNo("P0023").SetDisplayName(x.person.Name).SetState("ACTIVE").SetProofRef("historical").ExecX(ctx)
	return u.ID, object{"username": data["username"], "password": data["password"], "grant_type": "password"}
}

// phone23 员工从本人页面读取并只改手机号，保留原有其他填写。
func phone23(t *testing.T, e e2eCase, f *fixture, value string) {
	t.Helper()
	q := e2eTarget(e.selfView(t, f))
	q["mask"], q["values"] = []string{"phone"}, object{"phone": value}
	r := f.call(t, "my-entry/save", q, 200)
	require.Equal(t, e.caseID, r["caseId"])
}

// TestPER0023TransferHTTP 误开号已经填写的资料不丢，原账号重新登录后可继续保存。
func TestPER0023TransferHTTP(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	old, login := original23(t, e.x)
	guest := e2eGuest(e.x.fixture)
	guest.token = e.token
	phone23(t, e, guest, "+8613900000002")
	a, b := pair23(t, e.x)
	pause := pause23(t, e, e.x.reader)
	check := decision23(ownerCall23(t, e, "CHECK", pause), "TRANSFER", old)
	r := a.call(t, ownership23, check, 200)
	require.Equal(t, "CHECKED", r["state"])
	// 复核页面必须独立返回核对时选定的两方账号。
	page := b.call(t, ownership23, object{"caseId": e.caseID, "action": "READ"}, 200)
	require.Equal(t, float64(old), page["originalUserId"])
	require.Equal(t, float64(e.userID), page["suspendedUserId"])
	approveTransfer23(t, e, b, page)
	verifyTransfer23(t, e, old, login)
}

// approveTransfer23 复核人必须按同一份核对结果核准；已处理不能再移交。
func approveTransfer23(t *testing.T, e e2eCase, b *fixture, page object) {
	t.Helper()
	q := decision23(ownerCall23(t, e, "REVIEW", page["receipt"].(string)), "TRANSFER", uint32(page["originalUserId"].(float64)))
	r := b.call(t, ownership23, q, 200)
	require.Equal(t, "TRANSFERRED", r["state"])
	b.call(t, ownership23, q, 409)
}

// verifyTransfer23 平台绑定、旧入口及原单填写三处共同核验。
func verifyTransfer23(t *testing.T, e e2eCase, old uint32, login object) {
	t.Helper()
	db, ctx := e.x.db.Client, e.x.ctx
	require.Equal(t, user.StatusDisabled, *db.User.GetX(ctx, e.userID).Status)
	require.False(t, db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(e.userID)), hcmpersonbinding.EndedAtIsNil()).ExistX(ctx))
	access := db.HcmPerEntryAccess.Query().Where(hcmperentryaccess.UserID(int64(old)), hcmperentryaccess.State("WRITABLE")).OnlyX(ctx)
	require.Equal(t, e.caseID, fmt.Sprint(access.CaseID))
	f := e2eGuest(e.x.fixture)
	f.token = f.call(t, "login", login, 200)["access_token"].(string)
	require.Equal(t, "+8613900000002", e.selfView(t, f)["values"].(object)["phone"])
	phone23(t, e, f, "+8613900000003")
	require.Equal(t, "+8613900000003", e.selfView(t, f)["values"].(object)["phone"])
}

// TestPER0023TransferChangedHTTP 核准时重验原单、历史绑定和原账号，任何变化都作废旧结论。
func TestPER0023TransferChangedHTTP(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	a, b := pair23(t, e.x)
	old, _ := original23(t, e.x)
	pause := pause23(t, e, a)
	q := decision23(ownerCall23(t, e, "CHECK", pause), "TRANSFER", e.userID)
	a.call(t, ownership23, q, 409)
	r := a.call(t, ownership23, decision23(ownerCall23(t, e, "CHECK", pause), "TRANSFER", old), 200)
	db, ctx := e.x.db.Client, e.x.ctx
	d := db.HcmPerDocket.Query().Where(hcmperdocket.CaseID(int64Must23(t, e.caseID))).OnlyX(ctx)
	db.HcmPerDocket.UpdateOne(d).AddVersion(1).ExecX(ctx)
	// 即使复核页取得最新办理版本，原核对依据也不能继续用。
	last := r["receipt"].(string)
	b.call(t, ownership23, decision23(ownerCall23(t, e, "REVIEW", last), "TRANSFER", old), 409)
	r = a.call(t, ownership23, decision23(ownerCall23(t, e, "CHECK", last), "TRANSFER", old), 200)
	db.HcmPersonBinding.Update().Where(hcmpersonbinding.UserID(int64(old))).AddVersion(1).ExecX(ctx)
	b.call(t, ownership23, decision23(ownerCall23(t, e, "REVIEW", r["receipt"].(string)), "TRANSFER", old), 409)
	require.Equal(t, user.StatusDisabled, *db.User.GetX(ctx, e.userID).Status)
}

// TestPER0023TransferHoldHTTP 已封禁原号不得进入确定结论，待激活误开账号仅在复核后结束。
func TestPER0023TransferHoldHTTP(t *testing.T) {
	x := startFormal0037(t)
	id := pendingScoped24(t, x, "pendingtransfer")
	no, token := issue24(t, x.fixture, id, rand.Text())
	e := pendingCase23(t, x, id)
	old, login := original23(t, x)
	a, b := pair23(t, x)
	pause := pause23(t, e, x.fixture)
	db, ctx := x.db.Client, x.ctx
	db.User.UpdateOneID(old).SetStatus(user.StatusLocked).ExecX(ctx)
	a.call(t, ownership23, decision23(ownerCall23(t, e, "CHECK", pause), "TRANSFER", old), 409)
	db.User.UpdateOneID(old).SetStatus(user.StatusNormal).ExecX(ctx)
	// 复核只换回归属，不能让旧激活凭据重新有效。
	checked := a.call(t, ownership23, decision23(ownerCall23(t, e, "CHECK", pause), "TRANSFER", old), 200)
	b.call(t, ownership23, decision23(ownerCall23(t, e, "REVIEW", checked["receipt"].(string)), "TRANSFER", old), 200)
	consume24(t, x.fixture, consumeCall24{no: no, token: token, request: rand.Text(), want: 403})
	e.token = e2eGuest(x.fixture).call(t, "login", login, 200)["access_token"].(string)
	e2eCheckEntry(t, x.fixture, &e)
}

// pendingCase23 选择当前专号的原单，不能用同账套第一条登记代替。
func pendingCase23(t *testing.T, x *formal0037, id uint32) e2eCase {
	t.Helper()
	a := x.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.UserID(int64(id))).OnlyX(x.ctx)
	d := x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.CaseID(a.CaseID)).OnlyX(x.ctx)
	return e2eCase{x: x, userID: id, caseID: fmt.Sprint(d.CaseID), revision: fmt.Sprint(d.RevisionID)}
}

// TestPER0023TransferAmbiguousHTTP 禁止以另一个结论替换待复核移交，新增同人有效账号时保持停办。
func TestPER0023TransferAmbiguousHTTP(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	a, b := pair23(t, e.x)
	old, _ := original23(t, e.x)
	pause := pause23(t, e, a)
	r := a.call(t, ownership23, decision23(ownerCall23(t, e, "CHECK", pause), "TRANSFER", old), 200)
	last := r["receipt"].(string)
	b.call(t, ownership23, decision23(ownerCall23(t, e, "CHECK", last), "RESTORE", 0), 409)
	boundManager24(t, e.x, true, "former")
	b.call(t, ownership23, decision23(ownerCall23(t, e, "REVIEW", last), "TRANSFER", old), 409)
	require.Equal(t, user.StatusDisabled, *e.x.db.Client.User.GetX(e.x.ctx, e.userID).Status)
}

// TestPER0023ApprovedPauseHTTP 已批待到岗也必须先停存疑专号，保护动作不改已批准的修订。
func TestPER0023ApprovedPauseHTTP(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	e2eFillSelf(t, &e)
	e2eVerifyOriginals(t, &e)
	e2eNameReview(t, &e)
	e2eSubmitAndApprove(t, &e)
	pause23(t, e, e.x.reader)
	rev := e.x.db.Client.HcmRevision.GetX(e.x.ctx, int64Must23(t, e.revision))
	require.Equal(t, "APPROVED", rev.ApprovalState)
}

// TestPER0023CheckerChangedHTTP 核对人的原绑定版本变化后即使人员键还在，复核也须重新取证。
func TestPER0023CheckerChangedHTTP(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	a := newActivationManager24(t, e.x, true)
	registerPerson(t, "m3")
	b := boundManager24(t, e.x, true, "m3")
	pause := pause23(t, e, a.fixture)
	q := decision23(ownerCall23(t, e, "CHECK", pause), "RESTORE", 0)
	r := a.fixture.call(t, ownership23, q, 200)
	e.x.db.Client.HcmPersonBinding.Update().Where(hcmpersonbinding.UserID(int64(a.userID))).AddVersion(1).ExecX(e.x.ctx)
	approve := decision23(ownerCall23(t, e, "REVIEW", r["receipt"].(string)), "RESTORE", 0)
	b.fixture.call(t, ownership23, approve, 409)
	require.Equal(t, user.StatusDisabled, *e.x.db.Client.User.GetX(e.x.ctx, e.userID).Status)
}
