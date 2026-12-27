// 实际派发重验撤权、失效和预约，岗位变动不可越过正式或已批任职。
package server_test

import (
	"crypto/rand"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPERTransferLocked 已结期间和后续预约均不得被新调动改写。
func TestPERTransferLocked(t *testing.T) {
	for _, locked := range []bool{true, false} {
		a := transferSetup(t, true)
		if locked {
			a.allowPeriod(t, a.day.Format(time.DateOnly), "")
		} else {
			a.allowPeriod(t, "", a.day.AddDate(0, 0, 1).Format(time.DateOnly))
		}
		// 两种冲突都应在受理之前被拦截。
		a.reader.call(t, transferPath+"create", a.source(t, "co1", a.day), 409)
		db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
		if db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" || db.HcmPerSegment.Query().OnlyX(ctx).ValidUntil != nil {
			t.Fatal("锁期被改写")
		}
	}
}

// TestPERTransferPosition 已批准待调及当前实占都应防止岗位被提前停用。
func TestPERTransferPosition(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	a.authorize(t, "co1", time.Now().UTC().AddDate(0, 0, 2))
	for _, id := range []string{"4002", "4001"} {
		rows := a.call(t, "positions?orgUnitId="+id, nil, 200)
		row := rows["items"].([]any)[0].(object)
		a.putDirectory(t, fmt.Sprint("positions/", row["id"]), dirUpdate(row, "status", "OFF"), 409)
	}
	a.original(t)
}

// TestPERTransferRevoke 已预览后接收侧撤权，旧确认不得投递。
func TestPERTransferRevoke(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	source := a.source(t, "co1", a.day)
	saved := a.reader.call(t, transferPath+"create", source, 200)
	row := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	row = a.receive15(t, row)
	out := approvalConfirm(t, a.checker, approvalAction(row, "APPROVE"))
	cmd := entryAction(out, "DISPATCH")
	preview := a.reader.call(t, approvalPath+"preview", cmd, 200)
	// 预览完成后撤回接收方授权，旧的受理回执也不能泄露接收店。
	revoke := directRequest(t, a.fixture, a.userID, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = a.grant["id"], a.grant["version"]
	directCommit(t, a.fixture, revoke)
	cmd["proof"], cmd["requestId"] = preview["proof"], rand.Text()
	a.reader.call(t, approvalPath+"change", cmd, 403)
	a.reader.call(t, transferPath+"create", source, 403)
	a.original(t)
}

// recoveryAgent 登入以后只授予恢复所需的双侧资格。
func (a *transferEnv) recoveryAgent(t *testing.T) *fixture {
	t.Helper()
	handler := a.approvalAgent(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	id := a.db.Client.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	for _, obj := range []string{"a", "b"} {
		a.transferGrant(t, id, "transfer_execute", obj)
	}
	return handler
}

// TestPERTransferRestore 回查失败后独立授权恢复，原预约只转实一次。
func TestPERTransferRestore(t *testing.T) {
	a := transferSetup(t, true)
	a.allowPeriod(t, "", "")
	handler := a.recoveryAgent(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	out := a.authorize(t, "co1", a.day)
	failOnboardAudit(a.approvalEnv)
	wait := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	blocked := approvalConfirm(t, a.reader, entryAction(wait, "CHECK"))
	// 核清未生效才允许恢复。
	handler.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 403)
	handler = perLoginHTTP(t, a.fixture, handler.login)
	ready := approvalConfirm(t, handler, entryAction(blocked, "RESTORE"))
	q := entryAction(ready, "DISPATCH")
	approvalConfirm(t, a.reader, q)
	a.reader.call(t, approvalPath+"change", q, 200)
	if db.HcmPerSeat.Query().Where(hcmperseat.State("USED")).CountX(ctx) != 1 {
		t.Fatal("重复实占")
	}
	a.contiguous(t)
}
