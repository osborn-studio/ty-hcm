// 恢复、整单封止和未到岗取消必须分别核实资格、证据与原号。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// executionItems 原审批人没有执行、终止的默认许可。
func executionItems(items []object) []object {
	items = approvalItems(items)
	for _, action := range []string{"execute", "terminate"} {
		fields := object{"staffNo": []string{"read"}, "arrivalDate": []string{"read"}}
		if action == "execute" {
			for _, key := range []string{"name", "phone", "identity.kind", "identity.number", "store", "position", "date", "relation", "confirmation"} {
				fields[key] = []string{"read"}
			}
			fields["identity.photo"] = []string{"original"}
		}
		// 终止仍只核工号和到岗日，查验不授予工资和银行卡权限。
		p := object{"fields": fields, "states": []string{"READY", "CHECKING", "BLOCKED"}, "flow": "confirm", "node": "execute"}
		items = append(items, object{"id": "per." + action, "resource": "personnel", "action": action, "name": "执行" + action, "objects": items[0]["objects"], "profile": p})
	}
	return items
}

// executionActors 独立授权人只有处置资格。
func executionActors(t *testing.T) (*approvalEnv, *fixture, *executionProbe) {
	t.Helper()
	a := approvalWith(t, executionItems)
	f := a.approvalAgent(t, "execute", "terminate")
	p := entryProbe()
	p.install(f)
	p.install(a.reader)
	return a, f, p
}

// endRequest 业务原因不代替永久失效的证据。
func endRequest(v object) object {
	q := entryAction(v, "TERMINATE")
	q["reason"] = "核准未到岗"
	return q
}

// TestPERExecutionRestore 原审批保留，服务资格恢复时先重验，不能靠恢复动作投递。
func TestPERExecutionRestore(t *testing.T) {
	a, f, p := executionActors(t)
	out := executionReady(t, a)
	p.facts.Service = false
	blocked := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	f.call(t, approvalPath+"preview", endRequest(blocked), 403)
	f.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 403)
	p.facts.Service = true
	restored := approvalConfirm(t, f, entryAction(blocked, "RESTORE"))
	if restored["execution"] != "READY" || len(p.calls) != 0 {
		t.Fatal("恢复导致了投递")
	}
	// 旧版不允许再次恢复。
	f.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 409)
	approvalConfirm(t, f, entryAction(restored, "DISPATCH"))
	if len(p.calls) != 1 {
		t.Fatal("实际尝试次数错误")
	}
}

// TestPERExecutionCancel 未到日只记取消意图，不能提前释放。
func TestPERExecutionCancel(t *testing.T) {
	a, _, p := executionActors(t)
	saved := a.completeEntryOn(t, true, time.Now().UTC().AddDate(0, 0, 2).Format(time.DateOnly))
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	sent := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	out := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.reader.call(t, approvalPath+"preview", entryAction(out, "DISPATCH"), 409)
	q := entryAction(out, "CANCEL")
	q["reason"] = "到岗资格已失效"
	a.reader.call(t, approvalPath+"preview", q, 403)
	// 经核准取消才登记意图。
	p.facts.Arrived, p.facts.Permanent = false, true
	pending := approvalConfirm(t, a.reader, q)
	seat := a.db.Client.HcmPerSeat.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if pending["issue"] != "PER_CANCEL" || pending["execution"] != "READY" || seat.State != "HELD" || len(p.calls) != 0 {
		t.Fatal("提前释放或派发")
	}
}

// TestPERExecutionEnd 未尝试即永久失效，只有独立终止能关闭在办记录。
func TestPERExecutionEnd(t *testing.T) {
	a, f, p := executionActors(t)
	out := executionReady(t, a)
	stale := pendingAction(t, a.reader, entryAction(out, "DISPATCH"))
	p.facts.Arrived, p.facts.Permanent = false, true
	a.reader.call(t, approvalPath+"change", stale, 409)
	blocked := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	if blocked["issue"] != "PER_ARRIVAL" || len(p.calls) != 0 {
		t.Fatal("到岗已失效却投递")
	}
	// 原人不得自行终止，未经终止也不能重送。
	a.reader.call(t, approvalPath+"preview", endRequest(blocked), 403)
	a.reader.call(t, approvalPath+"preview", entryAction(blocked, "REOPEN"), 409)
	q := endRequest(blocked)
	done := approvalConfirm(t, f, q)
	f.call(t, approvalPath+"change", q, 200)
	a.verifyEnd(t, done)
}

// verifyEnd 检查持久化释放、原修订和新审批的分离。
func (a *approvalEnv) verifyEnd(t *testing.T, done object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	x := db.HcmExecution.Query().OnlyX(ctx)
	if x.State != "TERMINATED" || x.EvidenceRef == nil || db.HcmPerClaim.Query().OnlyX(ctx).State != "RELEASED" || db.HcmPerSeat.Query().OnlyX(ctx).State != "RELEASED" {
		t.Fatal("终止没有原子释放")
	}
	fresh := approvalConfirm(t, a.reader, entryAction(done, "REOPEN"))
	if fresh["state"] != "DRAFT" || fresh["revisionNo"] != "2" || fresh["execution"] != "" || fresh["executionVersion"] != "" || db.HcmExecution.Query().CountX(ctx) != 1 {
		t.Fatalf("终止后沿用旧批准 %v %v %q", fresh["state"], fresh["revisionNo"], fresh["execution"])
	}
	// 新修订必须独立再审。
	sent := approvalConfirm(t, a.reader, approvalAction(fresh, "SUBMIT"))
	if sent["state"] != "PENDING" || db.HcmExecution.Query().CountX(ctx) != 1 {
		t.Fatal("重送绕过审批")
	}
}
