// 误开专号的保护、实名核对和独立复核均从正式入口发起。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
)

const ownership23 = "enterprise-personnel/drafts/ownership"

// ownerCall23 按原单当前办理版本准备命令，核对和复核还必须匹配前一份回执。
func ownerCall23(t *testing.T, e e2eCase, action, previous string) object {
	t.Helper()
	d := e.x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.CaseID(int64Must23(t, e.caseID))).OnlyX(e.x.ctx)
	return object{"caseId": e.caseID, "revisionId": e.revision, "version": fmt.Sprint(d.Version), "requestId": rand.Text(), "action": action, "previous": previous}
}

// pause23 经办发起只暂停本单的专号，不可在同一请求中核准移交。
func pause23(t *testing.T, e e2eCase, f *fixture) string {
	t.Helper()
	q := ownerCall23(t, e, "PAUSE", "0")
	q["reason"] = "核对历史档案时发现已有账号"
	r := f.call(t, ownership23, q, 200)
	require.Equal(t, "PAUSED", r["state"])
	f.call(t, ownership23, q, 409)
	u := e.x.db.Client.User.GetX(e.x.ctx, e.userID)
	require.Equal(t, user.StatusDisabled, *u.Status)
	return r["receipt"].(string)
}

// TestPER0023PauseHTTP 已登录误开专号立即失效，旧会话不能读取本人原单。
func TestPER0023PauseHTTP(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	pause23(t, e, e.x.reader)
	guest := e2eGuest(e.x.fixture)
	guest.token = e.token
	guest.call(t, "enterprise-personnel-entry/status", object{"caseId": e.caseID}, 401)
}

// TestPER0023PendingPauseHTTP 用户管理也能保护尚未激活的账号，未用凭据必须撤销。
func TestPER0023PendingPauseHTTP(t *testing.T) {
	x := startFormal0037(t)
	id := pendingScoped24(t, x, "acctpending")
	issue24(t, x.fixture, id, rand.Text())
	a := x.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.UserID(int64(id))).OnlyX(x.ctx)
	d := x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.CaseID(a.CaseID)).OnlyX(x.ctx)
	e := e2eCase{x: x, userID: id, caseID: fmt.Sprint(d.CaseID), revision: fmt.Sprint(d.RevisionID)}
	pause23(t, e, x.fixture)
	c := x.db.Client.UserCredential.Query().Where(usercredential.UserID(id)).OnlyX(x.ctx)
	require.Empty(t, c.ActivateTokenHash)
}

// decision23 两次独立确认都要明确三项核验依据和结论。
func decision23(q object, conclusion string, original uint32) object {
	q["conclusion"] = conclusion
	if original != 0 {
		q["originalUserId"] = original
	}
	q["documentChecked"], q["historyChecked"], q["ownershipChecked"] = true, true, true
	if q["action"] == "CHECK" {
		q["reason"] = "当面核实证件、账号和历次绑定，核验凭据甲"
	}
	return q
}

// TestPER0023RestoreHTTP 存疑保持停办，更正核对后只能由另一自然人复核，原会话不复活。
func TestPER0023RestoreHTTP(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	a := newActivationManager24(t, e.x, true).fixture
	registerPerson(t, "m3")
	b := boundManager24(t, e.x, true, "m3").fixture
	pause := pause23(t, e, a)
	hold := a.call(t, ownership23, decision23(ownerCall23(t, e, "CHECK", pause), "UNRESOLVED", 0), 200)
	require.Equal(t, "UNRESOLVED", hold["state"])
	b.call(t, ownership23, decision23(ownerCall23(t, e, "REVIEW", hold["receipt"].(string)), "RESTORE", 0), 409)
	q := decision23(ownerCall23(t, e, "CHECK", hold["receipt"].(string)), "RESTORE", 0)
	e.x.reader.call(t, ownership23, q, 403)
	result := a.call(t, ownership23, q, 200)
	require.Equal(t, "CHECKED", result["state"])
	reviewRestore23(t, e, a, b)
}

// reviewRestore23 核对人无法自审，第二位能查阅密封依据并恢复原专号。
func reviewRestore23(t *testing.T, e e2eCase, a, b *fixture) {
	page := b.call(t, ownership23, object{"caseId": e.caseID, "action": "READ"}, 200)
	require.Equal(t, "当面核实证件、账号和历次绑定，核验凭据甲", page["reason"])
	q := decision23(ownerCall23(t, e, "REVIEW", page["receipt"].(string)), "RESTORE", 0)
	a.call(t, ownership23, q, 403)
	result := b.call(t, ownership23, q, 200)
	require.Equal(t, "RESTORED", result["state"])
	b.call(t, ownership23, q, 409)
	guest := e2eGuest(e.x.fixture)
	guest.token = e.token
	guest.call(t, "enterprise-personnel-entry/status", object{"caseId": e.caseID}, 401)
	e.token = e2eLogin(t, e.x.fixture, e.login, e2ePassword)
	e2eCheckEntry(t, e.x.fixture, &e)
}

// TestPER0023CheckRevokedHTTP 同一自然人换账号也回避，核对人撤权后原结论不能生效。
func TestPER0023CheckRevokedHTTP(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	a := newActivationManager24(t, e.x, true)
	registerPerson(t, "m3")
	b := boundManager24(t, e.x, true, "m3").fixture
	same := newActivationManager24(t, e.x, true).fixture
	pause := pause23(t, e, e.x.reader)
	q := decision23(ownerCall23(t, e, "CHECK", pause), "RESTORE", 0)
	q["documentChecked"] = false
	a.fixture.call(t, ownership23, q, 400)
	q["documentChecked"] = true
	r := a.fixture.call(t, ownership23, q, 200)
	approve := decision23(ownerCall23(t, e, "REVIEW", r["receipt"].(string)), "RESTORE", 0)
	same.call(t, ownership23, approve, 403)
	revokeActivationWrite24(t, e.x.fixture, a)
	b.call(t, ownership23, approve, 409)
	require.Equal(t, user.StatusDisabled, *e.x.db.Client.User.GetX(e.x.ctx, e.userID).Status)
}

// TestPER0023PendingResumeHTTP 未激活专号复核无误后仍禁登，须重新当面领取票据。
func TestPER0023PendingResumeHTTP(t *testing.T) {
	x := startFormal0037(t)
	id := pendingScoped24(t, x, "pendingresume")
	no, token := issue24(t, x.fixture, id, rand.Text())
	access := x.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.UserID(int64(id))).OnlyX(x.ctx)
	d := x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.CaseID(access.CaseID)).OnlyX(x.ctx)
	e := e2eCase{x: x, userID: id, caseID: fmt.Sprint(d.CaseID), revision: fmt.Sprint(d.RevisionID)}
	a, b := pair23(t, x)
	pause := pause23(t, e, x.fixture)
	checked := a.call(t, ownership23, decision23(ownerCall23(t, e, "CHECK", pause), "RESTORE", 0), 200)
	b.call(t, ownership23, decision23(ownerCall23(t, e, "REVIEW", checked["receipt"].(string)), "RESTORE", 0), 200)
	// 暂停前的激活票失效，单据继续留给原来的人。
	require.Equal(t, user.StatusPending, *x.db.Client.User.GetX(x.ctx, id).Status)
	consume24(t, x.fixture, consumeCall24{no: no, token: token, request: rand.Text(), want: 403})
	fresh, secret := issue24(t, x.fixture, id, rand.Text())
	require.NotEqual(t, no, fresh)
	consume24(t, x.fixture, consumeCall24{no: fresh, token: secret, request: rand.Text(), want: 200})
}

// pair23 构造两个分别绑定、有用户管理写权限的实名账号。
func pair23(t *testing.T, x *formal0037) (*fixture, *fixture) {
	t.Helper()
	registerPerson(t, "m3")
	return newActivationManager24(t, x, true).fixture, boundManager24(t, x, true, "m3").fixture
}
