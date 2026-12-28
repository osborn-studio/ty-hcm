// P58 补核取消后的新单必须重新核验、审批及亲验，不能只证明新稿存在。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// TestPER0071ReopenedHire 误确认未入职后重开，旧批准不能复用且只新增一次实占。
func TestPER0071ReopenedHire(t *testing.T) {
	reopenedHire71(t)
}

// reopenedHire71 取消来自正式未到岗确认，新单继续走独立审批而非恢复旧执行。
func reopenedHire71(t *testing.T) {
	x := startFormal0037(t)
	old, original := cancelApproved71(t, x)
	got := x.doubleClick43(t, old)
	next := x.db.Client.HcmPerDocket.Query().Where(d.Kind("ENTRY"), d.CaseIDNEQ(old.CaseID)).OnlyX(x.ctx)
	x.verifyReissue43(t, old, got)
	// 旧批准在新单已建后也不能重新确认到岗。
	x.reader.call(t, approvalPath+"preview", entryAction(original, "DISPATCH"), 409)
	finishReopened71(t, x, next)
	require.Equal(t, "CANCELLED", x.db.Client.HcmPerDocket.GetX(x.ctx, old.ID).Stage)
	require.Equal(t, 2, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
	require.Equal(t, 2, x.db.Client.HcmPerSeat.Query().Where(s.State("USED")).CountX(x.ctx))
	require.Zero(t, x.db.Client.HcmPerSeat.Query().Where(s.State("HELD")).CountX(x.ctx))
}

// cancelApproved71 本人资料、核验及原独立批准齐备后，由获权到岗人误确认未到。
func cancelApproved71(t *testing.T, x *formal0037) (*ent.HcmPerDocket, object) {
	t.Helper()
	row := x.register0037(t)
	v, approved := x.approve0037(t, row)
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "execute")
	reasonVault0016(t, v.reader)
	q := cancel0017(approved, "NO_SHOW")
	q["reason"] = "合成场景误确认未到后重新办理"
	require.Equal(t, "TERMINATED", approvalConfirm(t, v.reader, q)["execution"])
	return x.db.Client.HcmPerDocket.GetX(x.ctx, row.ID), approved
}

// finishReopened71 新单旧核验无效，重新逐项核验、独立批准及亲验后才可入职。
func finishReopened71(t *testing.T, x *formal0037, row *ent.HcmPerDocket) {
	t.Helper()
	v := &intake0035{originals21: &originals21{approvalEnv: x.approvalEnv, store: x.store, d: row}, ctx: x.ctx}
	v.readDraft0037(t)
	v.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
	v.verifyAllEntries37(t)
	t.Log("新单全部核验完成，准备重新送审")
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, v.checker, sent)
	approved := approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	x.arrive0037(t, v, approved)
}
