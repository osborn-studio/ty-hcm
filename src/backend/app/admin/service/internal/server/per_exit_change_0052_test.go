// 使用独立授权、真实入职和已批准的登记验证离职关联单。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestPER0066ExitContract 对照两个生成物，增量字段不增设路径。
func TestPER0066ExitContract(t *testing.T) {
	root := perRoutesRoot(t)
	for file, fields := range map[string][]string{
		perRoutesOpenAPIFile: {"exitChange:", "schemas/PersonnelExitChange'", "PersonnelExitChange:", "lastDay:", "revoke:"},
		perRoutesClientFile:  {"exitChange: hcmservicev1_PersonnelExitChange", "type hcmservicev1_PersonnelExitChange", "lastDay: string", "revoke: boolean"},
	} {
		doc := strings.Join(perRoutesLines(t, filepath.Join(root, file)), "\n")
		for _, field := range fields {
			if !strings.Contains(doc, field) {
				t.Fatal(file, field)
			}
		}
	}
}

// exitCatalog52 为每项离职改动单独建立授权，不使用发起离职权替代。
func exitCatalog52(items []object) []object {
	items = exitClosingItems(items)
	read := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
	items = append(items, object{"id": "per.exit_withdraw", "action": "exit_withdraw", "resource": "personnel", "objects": items[0]["objects"], "name": "撤回", "profile": approvalProfile("withdraw", read)})
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"write"}}
	for _, act := range []string{"reschedule_exit", "cancel_exit"} {
		profile := object{"flow": "submit", "node": "submit", "states": []string{"DRAFT"}, "fields": fields}
		items = append(items, object{"id": "per." + act, "action": act, "resource": "personnel", "objects": items[0]["objects"], "name": act, "profile": profile})
	}
	return items
}

// futureExit52 通过核准件建立最后工作日为明天的待离职。
func futureExit52(t *testing.T) *closing0017 {
	t.Helper()
	a := setupTermCatalog(t, exitCatalog52)
	a.day = a.day.AddDate(0, 0, 2)
	c := approvedExit0017(t, a)
	installPool0015(t, a.fixture)
	reasonVault0016(t, a.reader)
	perDirect(t, a.fixture, a.userID, "reschedule_exit")
	perDirect(t, a.fixture, a.userID, "cancel_exit")
	perDirect(t, a.fixture, a.userID, "exit_withdraw")
	return c
}

// TestPER0052Cancel 先撤回一次，再以新号重审，原执行只能在取消实际成功时封止。
func TestPER0052Cancel(t *testing.T) {
	a := futureExit52(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	bad := a.change52("CANCEL_EXIT")
	bad["exitChange"] = object{}
	a.reader.call(t, approvalPath+"preview", bad, 400)
	sent := approvalConfirm(t, a.reader, a.change52("CANCEL_EXIT"))
	approvalConfirm(t, a.reader, approvalAction(sent, "WITHDRAW"))
	if db.HcmPerExitCurrent.Query().OnlyX(ctx).State != "PENDING" || db.HcmPerDelivery.Query().OnlyX(ctx).State != "PENDING" {
		t.Fatal("撤回改变原截止")
	}
	// 生效后原占用仍保留，已撤销的旧截止不得停权。
	sent = approvalConfirm(t, a.reader, a.change52("CANCEL_EXIT"))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(a.row.ID)).OnlyX(ctx)
	if e.State != "TERMINATED" || e.TerminateCommandID == nil || db.HcmPerExitCurrent.Query().OnlyX(ctx).ClosedAt == nil || db.HcmPerDelivery.Query().OnlyX(ctx).State != "CANCELLED" || db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" {
		t.Fatal("未同步关闭")
	}
}

// TestPER0052LockOnApprove 审批前新增锁期必须重查，范围相邻不得拒绝，改值不能套用旧签名。
func TestPER0052LockOnApprove(t *testing.T) {
	a := futureExit52(t)
	a.lockBusiness(t, "EXIT", a.day.AddDate(0, 0, 4))
	q := pendingAction(t, a.reader, a.change52("RESCHEDULE_EXIT"))
	q["exitChange"] = object{"lastDay": a.day.Format(time.DateOnly)}
	a.reader.call(t, approvalPath+"change", q, 409)
	sent := approvalConfirm(t, a.reader, a.change52("RESCHEDULE_EXIT"))
	p := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	a.lockBusiness(t, "EXIT", a.day.AddDate(0, 0, 1))
	a.checker.call(t, approvalPath+"change", p, 409)
}

// TestPER0052EarlierLock 提前也要包含新末日，不能只查旧末日以后的锁。
func TestPER0052EarlierLock(t *testing.T) {
	a := futureExit52(t)
	day := a.day.AddDate(0, 0, -2)
	a.lockBusiness(t, "EXIT", day)
	q := a.change52("RESCHEDULE_EXIT")
	q["exitChange"] = object{"lastDay": day.Format(time.DateOnly)}
	a.reader.call(t, approvalPath+"preview", q, 409)
}

// change52 取消不传末日，改期带新末日。
func (a *closing0017) change52(action string) object {
	q := entryAction(a.ready, action)
	q["reason"] = "合成工作安排改变"
	if action == "RESCHEDULE_EXIT" {
		q["exitChange"] = object{"lastDay": a.day.AddDate(0, 0, 3).Format(time.DateOnly)}
	}
	return q
}

// TestPER0052Reschedule 独立送审不改原单，批准换代并拒绝旧意图和同键改值。
func TestPER0052Reschedule(t *testing.T) {
	a := futureExit52(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	first := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	q := a.change52("RESCHEDULE_EXIT")
	a.checker.call(t, approvalPath+"preview", q, 403)
	sent := approvalConfirm(t, a.reader, q)
	if sent["state"] != "PENDING" || sent["caseId"] == a.ready["caseId"] || db.HcmPerExitCurrent.Query().OnlyX(ctx).Version != first.Version {
		t.Fatal("未独立受理")
	}
	// 在途改期排斥另办。重放与异义必须分开。
	a.reader.call(t, approvalPath+"preview", a.change52("CANCEL_EXIT"), 409)
	if a.reader.call(t, approvalPath+"change", q, 200)["caseId"] != sent["caseId"] {
		t.Fatal("重复另立")
	}
	q["exitChange"] = object{"lastDay": a.day.Format(time.DateOnly)}
	a.reader.call(t, approvalPath+"change", q, 409)
	a.approve52(t, sent)
}

// approve52 回读工作、提交人、旧指令和新截止。
func (a *closing0017) approve52(t *testing.T, sent object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	approved := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	cut := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	link := db.HcmPerDocket.Query().Where(hcmperdocket.Kind("RESCHEDULE_EXIT")).OnlyX(ctx)
	if approved["assignmentLast"] != a.day.AddDate(0, 0, 3).Format(time.DateOnly) || len(approved["exitItems"].([]any)) != 0 {
		t.Fatal("回执串用原离职")
	}
	if approved["execution"] != "APPLIED" || link.Stage != "APPLIED" || cut.CutoffEpoch != 2 || cut.SubmitBindingID != *a.row.SubmitterBindingID || !cut.LastDay.Equal(a.day.AddDate(0, 0, 3)) {
		t.Fatal("生效未准确换代")
	}
	// 收权投递仅保留新代。
	old := db.HcmPerDelivery.Query().Where(hcmperdelivery.State("CANCELLED")).OnlyX(ctx)
	next := db.HcmPerDelivery.Query().Where(hcmperdelivery.State("PENDING")).OnlyX(ctx)
	if old.InstructionKey == next.InstructionKey || next.InstructionKey != *cut.CutKey || cut.CutAt != nil {
		t.Fatal("旧意图未失效")
	}
}

// TestPER0052Late 截止后禁止新申请，已收权时通用执行不得代替确认。
func TestPER0052Late(t *testing.T) {
	a := approvedExit0017(t, setupTermCatalog(t, exitCatalog52))
	perDirect(t, a.fixture, a.userID, "cancel_exit")
	a.reader.call(t, approvalPath+"preview", a.change52("CANCEL_EXIT"), 409)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	cut := db.HcmPerExitCurrent.Query().Where(hcmperexitcurrent.ClosedAtIsNil()).OnlyX(ctx)
	task := db.HcmPerDelivery.Query().Where(hcmperdelivery.InstructionKey(*cut.CutKey)).OnlyX(ctx)
	writeFixtureCut(t, fixtureCut{db: db, ctx: ctx, cut: cut, task: task, at: time.Now().UTC()})
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
}

// TestPER0052Recovery 核查恢复时必须读取现有工作和资料版，不能用失效的卡覆盖。
func TestPER0052Recovery(t *testing.T) {
	a := futureExit52(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	d := tx.HcmPerDocket.Query().Where(hcmperdocket.Kind("EXIT")).OnlyX(ctx)
	r := perstore.ExitRecovery{Day: a.day}
	if err := r.Load(ctx, tx, d); err != nil || len(r.Segments) == 0 {
		t.Fatal("未取回原工作", err)
	}
}
