// 核实和终审期间证据换版、停权已办与归还失败的数据库边界。
package server_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0054ActionDomains 两项授权同时具备也不得由核实人经办，切换旧入口后仍走登记原单。
func TestPER0054ActionDomains(t *testing.T) {
	a := verified0054(t)
	perDirect(t, a.fixture, a.account, "exit")
	perDirect(t, a.fixture, a.account, "exit_replace")
	cutover18(t, a.approvalEnv)
	a.officer = perLoginHTTP(t, a.fixture, a.officer.login)
	q := entryAction(a.ready, "EXIT_REPLACE")
	a.checker.call(t, approvalPath+"preview", q, 403)
	q["reason"] = "变更截止日"
	a.officer.call(t, approvalPath+"preview", q, 400)
	delete(q, "reason")
	// 两个受理域不可互相回放，未登记旧请求仍由旧入口判定。
	approvalConfirm(t, a.officer, q)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	for _, name := range []string{"PER_VERIFY_EXIT_REPLACEMENT", "PER_EXIT_REPLACE"} {
		if db.HcmCommand.Query().Where(hcmcommand.ActionCode(name)).CountX(ctx) != 1 {
			t.Fatal("缺少独立受理域", name)
		}
	}
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "RESTORE"), 409)
	a.officer.call(t, approvalPath+"preview", endRequest(a.ready), 403)
}

// TestPER0054InvalidEvidence 原安排截止升代和原执行换版都必须重新独立核实。
func TestPER0054InvalidEvidence(t *testing.T) {
	a := verified0054(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	c := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	old := pendingAction(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	db.HcmPerExitCurrent.UpdateOne(c).AddVersion(1).AddCutoffEpoch(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"change", old, 409)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "EXIT_REPLACE"), 409)
	a.checker.call(t, approvalPath+"preview", entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"), 409)
}

// TestPER0054InvalidExecution 在意图和代次相符的原单上重新核实，执行换版后证据失效。
func TestPER0054InvalidExecution(t *testing.T) {
	a := verified0054(t)
	approvalConfirm(t, a.checker, entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT"))
	blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	a.officer.call(t, approvalPath+"preview", entryAction(blocked, "EXIT_REPLACE"), 409)
	a.officer.call(t, approvalPath+"preview", endRequest(blocked), 403)
}

// TestPER0054Rollback 终审切换时发现停权投递未清，整笔回滚，原执行、截止、签署均未动。
func TestPER0054Rollback(t *testing.T) {
	a := verified0054(t)
	sent := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	q := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	delivery := db.HcmPerDelivery.Query().Where(hcmperdelivery.Kind("EXIT_CUT")).OnlyX(ctx)
	db.HcmPerDelivery.UpdateOne(delivery).SetLeaseUntil(time.Now().Add(time.Hour)).AddVersion(1).ExecX(ctx)
	a.checker.call(t, approvalPath+"change", q, 409)
	// 签署命令和原单封存不能残留一半。
	orig := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	ins := db.HcmPerInstruction.Query().Where(hcmperinstruction.ExecutionID(orig.ID)).OnlyX(ctx)
	if orig.State != "READY" || ins.SealedAt != nil || db.HcmPerExitCurrent.Query().OnlyX(ctx).ClosedAt != nil ||
		db.HcmCommand.Query().Where(hcmcommand.RequestKey(q["requestId"].(string))).ExistX(ctx) {
		t.Fatal("批准失败仍切换了原办理")
	}
}

// TestPER0054AlreadyCut 已经实际停权也不再补发，不能以旧派发入口替代正式确认。
func TestPER0054AlreadyCut(t *testing.T) {
	a := verified0054(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	at := time.Now().UTC().Truncate(time.Microsecond)
	intent := db.HcmPerDelivery.Query().Where(hcmperdelivery.Kind("EXIT_CUT")).OnlyX(ctx)
	writeFixtureCut(t, fixtureCut{db: db, ctx: ctx, cut: old, task: intent, at: at})
	sent := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	// 同一已执行的停权和在用编制、交接仍未动。
	now := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	if now.CutAt == nil || !now.CutAt.Equal(at) || *now.CutKey != *old.CutKey || db.HcmPerDelivery.Query().Where(hcmperdelivery.Kind("EXIT_CUT")).OnlyX(ctx).ID != intent.ID ||
		db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" || db.HcmPerHandoff.Query().ExistX(ctx) {
		t.Fatal("替代重复停权、动了在用编制或交接")
	}
	signer := independentOfficer0054(t, a)
	signer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
}

// TestPER0054ReplaceAfterProcessorCut 真实处理器停权后仍可替代原安排，继承回执不再升代。
func TestPER0054ReplaceAfterProcessorCut(t *testing.T) {
	a := verified0054(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	a.processorCut0054(t)
	old := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	intent := db.HcmPerDelivery.Query().Where(hcmperdelivery.Kind("EXIT_CUT")).OnlyX(ctx)
	if old.CutAt == nil || intent.State != "SUCCESS" || intent.Attempt != 1 || intent.ReceiptKey == nil || intent.ReceiptRef == nil {
		t.Fatal("真实处理器未写出停权结果")
	}
	epoch := db.HcmAccountEpoch.GetX(ctx, int64(a.userID)).Version
	sent := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	// 继承同一停权回执和实际时刻，不再升代，也不重复停权。
	now := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	after := db.HcmPerDelivery.Query().Where(hcmperdelivery.Kind("EXIT_CUT")).OnlyX(ctx)
	if now.CutAt == nil || !now.CutAt.Equal(*old.CutAt) || *now.CutKey != *old.CutKey ||
		after.ID != intent.ID || after.State != "SUCCESS" || after.Attempt != 1 || *after.ReceiptKey != *intent.ReceiptKey ||
		db.HcmAccountEpoch.GetX(ctx, int64(a.userID)).Version != epoch ||
		db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" || db.HcmPerHandoff.Query().ExistX(ctx) {
		t.Fatal("替代重复停权、升代或动了在用编制与交接")
	}
}

// processorCut0054 由真实到期停权处理器执行原安排，最后工作日已过，按数据库实际时刻判断。
func (a *closing0017) processorCut0054(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	cut := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	task := db.HcmPerDelivery.Query().Where(hcmperdelivery.InstructionKey(*cut.CutKey)).OnlyX(ctx)
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		_, err := directory.RunExitCut(ctx, tx, task)
		return err
	}).Err)
}

// TestPER0054NewOwner 未停权的原指令改由新责任人承担，原审批人失权不影响新办理。
func TestPER0054NewOwner(t *testing.T) {
	a := verified0054(t)
	sent := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	requireNewOwner0054(t, a, ready)
}

// requireNewOwner0054 旧审批人不再有权，新安排仍由当前提交人负责。
func requireNewOwner0054(t *testing.T, a *closing0017, ready object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	signer := independentOfficer0054(t, a)
	reviewer := db.HcmPerInvolvement.Query().Where(hcmperinvolvement.RoleCode("REVIEW")).OnlyX(ctx)
	db.HcmPersonBinding.UpdateOneID(reviewer.RoleBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
	signer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	// 专用办理资格与原派发资格分开授予。
	b := db.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey("m4")).OnlyX(ctx)
	perDirect(t, a.fixture, b.UserID, "confirm_exit")
	q := entryAction(ready, "CONFIRM_EXIT")
	signer.call(t, approvalPath+"preview", q, 409)
	if db.HcmPerHandoff.Query().ExistX(ctx) || db.HcmPerEmployment.Query().OnlyX(ctx).ExitRef != nil {
		t.Fatal("未停权已交接")
	}
	a.currentCut0054(t)
	out := approvalConfirm(t, signer, q)
	signer.call(t, approvalPath+"change", q, 200)
	if out["execution"] != "APPLIED" || db.HcmPerHandoff.Query().CountX(ctx) != len(exitList()) {
		t.Fatal("旧人失权影响了新安排执行或交接")
	}
}

// currentCut0054 只回报当前有效安排，旧安排不得补记实际时间，字段口径与处理器一致。
func (a *closing0017) currentCut0054(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	cut := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	task := db.HcmPerDelivery.Query().Where(hcmperdelivery.InstructionKey(*cut.CutKey)).OnlyX(ctx)
	writeFixtureCut(t, fixtureCut{db: db, ctx: ctx, cut: cut, task: task, at: time.Now().UTC()})
}

// TestPER0054NoLegacyTermination 有通用终止资格也不能终止旧离职或为未登记单发起替代。
func TestPER0054NoLegacyTermination(t *testing.T) {
	a := setupTermCatalog(t, replacementCatalog0054)
	officer := a.approvalAgent(t, "exit_terminate", "verify_exit_replacement", "exit_replace")
	perDirect(t, a.fixture, a.userID, "exit")
	perDirect(t, a.fixture, a.account, "exit_approve")
	a.allowPeriod(t, "", "")
	out := a.exitApproved(t, a.exitSource(t, exitList()))
	officer.call(t, approvalPath+"preview", endRequest(out), 403)
	officer.call(t, approvalPath+"preview", entryAction(out, "VERIFY_EXIT_REPLACEMENT"), 403)
	officer.call(t, approvalPath+"preview", entryAction(out, "EXIT_REPLACE"), 403)
}

// independentOfficer0054 原审批人结束绑定后，由第四位有独立执行授权的合成人员继续办理。
func independentOfficer0054(t *testing.T, a *closing0017) *fixture {
	t.Helper()
	const key = "PLAT_VERIFIED_PEOPLE_FILE"
	raw, err := os.ReadFile(os.Getenv(key))
	ensure(t, err)
	var rows []object
	ensure(t, json.Unmarshal(raw, &rows))
	rows = append(rows, object{"tenantId": 1, "bookId": "1", "personKey": "m4", "name": "独立离职办理", "evidenceRef": "m4-per"})
	raw, err = json.Marshal(rows)
	ensure(t, err)
	path := filepath.Join(t.TempDir(), "per-officer.json")
	ensure(t, os.WriteFile(path, raw, 0600))
	t.Setenv(key, path)
	// 实际开户和登录，不能继承审批账号的动作。
	in := editorInput(t, a.fixture)
	data := in["directory"].(object)["data"].(object)
	data["username"], in["personKey"] = "exit_confirm_agent", "m4"
	a.call(t, editorPath+"/preview", in, 200)
	id := a.call(t, editorPath+"/apply", in, 200)["id"]
	perDirect(t, a.fixture, id, "exit_execute")
	return perLoginHTTP(t, a.fixture, object{"username": data["username"], "password": data["password"], "grant_type": "password"})
}
