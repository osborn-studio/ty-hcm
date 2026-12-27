// 已批准入职与原绑定的永久终结。换绑、撤权及离职都由锁内原件核实，不采信说明。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	"go-wind-admin/pkg/entgo/viewer"
)

// arrivalEnd16 先批准并核对本次到岗依据，另给一名非经办、非查验人终止资格。
func arrivalEnd16(t *testing.T) *registeredExecution {
	t.Helper()
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	perDirect(t, a.fixture, a.account, "terminate")
	reasonVault0016(t, a.checker)
	return a
}

// closeBinding16 模拟账号服务关闭一次真实绑定，保持账号在职，不产生离职原单。
func (a *registeredExecution) closeBinding16(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPersonBinding.UpdateOneID(a.before.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
}

// blockIdentity16 申请处置只登记受阻，不能代替独立终止，也不能提前释放占用。
func (a *registeredExecution) blockIdentity16(t *testing.T, from object) object {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	b := approvalConfirm(t, a.officer, entryAction(from, "BLOCK"))
	e := db.HcmExecution.Query().OnlyX(ctx)
	if b["execution"] != "BLOCKED" || b["issue"] != "PER_IDENTITY_LOST" || e.AttemptNo != 0 || e.TerminateCommandID != nil ||
		db.HcmPerInstruction.Query().OnlyX(ctx).SealedAt != nil || db.HcmPerClaim.Query().OnlyX(ctx).State != "OPEN" {
		t.Fatal("绑定正式结束后未按受阻保留在办", b["issue"])
	}
	return b
}

// closeIdentity16 原绑定不能恢复时仍需独立终止，重复请求只封一次。
func (a *registeredExecution) closeIdentity16(t *testing.T, b object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	q := endRequest(b)
	done := approvalConfirm(t, a.checker, q)
	a.checker.call(t, approvalPath+"change", q, 200)
	d := db.HcmPerDecision.Query().Where(hcmperdecision.State("COMPLETED")).OnlyX(ctx)
	e := db.HcmExecution.Query().OnlyX(ctx)
	// 独立处置的命令号必须回指同一终止证据，且绝无实际生效。
	if done["execution"] != "TERMINATED" || d.ActorKey != "m2" || e.TerminateCommandID == nil || *e.TerminateCommandID != d.CommandID ||
		db.HcmPerInstruction.Query().OnlyX(ctx).SealedAt == nil || db.HcmPerClaim.Query().OnlyX(ctx).State != "RELEASED" ||
		db.HcmPerSeat.Query().OnlyX(ctx).State != "RELEASED" || db.HcmPerEffect.Query().ExistX(ctx) {
		t.Fatal("终止未独立封代并释放原占用")
	}
}

// TestPER0016EndIndependent 登记本单身份失效的人虽有终止授权，仍须交另一人核实处理。
func TestPER0016EndIndependent(t *testing.T) {
	a := arrivalEnd16(t)
	a.closeBinding16(t)
	b := a.blockIdentity16(t, a.ready)
	a.officer.call(t, approvalPath+"preview", endRequest(b), 403)
	a.closeIdentity16(t, b)
}

// TestPER0016ReboundTermination 在职账号换绑与仅解绑均永久结束原段，新身份不能延续旧段。
func TestPER0016ReboundTermination(t *testing.T) {
	for _, mode := range []string{"解绑", "绑定他人"} {
		t.Run(mode, func(t *testing.T) {
			a := arrivalEnd16(t)
			a.closeBinding16(t)
			if mode == "绑定他人" {
				db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
				old := db.HcmPersonBinding.GetX(ctx, a.before.OwnerBindingID)
				db.HcmPersonBinding.Create().SetUserID(old.UserID).SetPersonKey("m4").SetEvidenceRef("approved-new").SetBoundAt(*old.EndedAt).ExecX(ctx)
			}
			a.checker.call(t, approvalPath+"preview", endRequest(a.ready), 409)
			b := a.blockIdentity16(t, a.ready)
			a.closeIdentity16(t, b)
		})
	}
}

// TestPER0016ScopeTermination 临时撤权登记为依赖，说明不足以终止。旧段随后关闭须按新事实重新登记。
func TestPER0016ScopeTermination(t *testing.T) {
	a := arrivalEnd16(t)
	a.revokeEntry0016(t)
	b := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	if b["issue"] != "PER_DEPENDENCY" {
		t.Fatal("临时失权被当作永久依据")
	}
	a.checker.call(t, approvalPath+"preview", endRequest(b), 403)
	a.closeBinding16(t)
	a.checker.call(t, approvalPath+"preview", endRequest(b), 409)
	again := a.blockIdentity16(t, b)
	a.closeIdentity16(t, again)
}

// TestPER0016BindingVersion 原因未变但依据原件已换版也必须重签。登记与终止都读服务端原件。
func TestPER0016BindingVersion(t *testing.T) {
	a := arrivalEnd16(t)
	a.closeBinding16(t)
	b := a.blockIdentity16(t, a.ready)
	old := pendingAction(t, a.checker, endRequest(b))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPersonBinding.UpdateOneID(a.before.OwnerBindingID).AddVersion(1).ExecX(ctx)
	a.checker.call(t, approvalPath+"change", old, 409)
	a.checker.call(t, approvalPath+"preview", endRequest(b), 409)
	again := a.blockIdentity16(t, b)
	a.closeIdentity16(t, again)
}

// TestPER0016BindingRecovered 模拟更正已结束的原绑定。旧终止依据不得继续使用，恢复仍需实际亲验。
func TestPER0016BindingRecovered(t *testing.T) {
	a := arrivalEnd16(t)
	a.closeBinding16(t)
	b := a.blockIdentity16(t, a.ready)
	old := pendingAction(t, a.checker, endRequest(b))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPersonBinding.UpdateOneID(a.before.OwnerBindingID).ClearEndedAt().AddVersion(1).ExecX(ctx)
	a.checker.call(t, approvalPath+"change", old, 409)
	// 恢复只将执行还原为待处理，重新确认后才允许实际投递。
	a.ready = approvalConfirm(t, a.officer, entryAction(b, "RESTORE"))
	a.inspectOther16(t)
	a.applyOnce16(t)
}

// TestPER0016DisabledEnd 原经办正常停用即使同时结束绑定也不能触发身份受阻。
func TestPER0016DisabledEnd(t *testing.T) {
	a := execution0017(t)
	editorAction(t, a.fixture, a.executionOwner(t), "DISABLE")
	a.closeBinding16(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "BLOCK"), 409)
	a.inspectOther16(t)
	a.applyOnce16(t)
}
