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
