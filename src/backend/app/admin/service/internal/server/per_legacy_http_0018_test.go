// 通过真实旧路由核验回读、完结、撤回与受阻关闭，所有业务在开关切换前生成。
package server_test

import (
	"crypto/rand"
	"fmt"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0018LookupNames 伪造服务、借其他方法和混合载荷均不能获得原草稿回执。
func TestPER0018LookupNames(t *testing.T) {
	a := legacyFixture18(t)
	q := draftCreate()
	a.reader.call(t, draftPath+"create", q, 200)
	cutover18(t, a)
	before := legacyCounts18(t, a.fixture)
	for _, op := range []string{"", "ReadPersonnelDraft", "MatchPersonnel", "PendingPersonnel", "PreviewPersonnelDraft",
		"CreatePersonnelDraft/", "/other/CreatePersonnelDraft", "/admin.service.v1.EnterprisePersonnel/CreatePersonnelDraft", "CreatePersonnelTerm"} {
		a.reader.call(t, legacyLookup18, object{"operation": op, "draft": q}, 400)
	}
	// 一个请求只能核对一项原始命令。
	a.reader.call(t, legacyLookup18, object{"operation": "CreatePersonnelDraft", "draft": q, "term": object{}}, 400)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("无效回查仍留下了写入")
	}
}

// TestPER0018SavedReceipt 旧草稿保存和作废分别按原受理查询，回执不能充当旧稿恢复入口。
func TestPER0018SavedReceipt(t *testing.T) {
	a := legacyFixture18(t)
	row := a.reader.call(t, draftPath+"create", draftCreate(), 200)
	save := draftSave(row, "staffNo", "0008")
	saved := a.reader.call(t, draftPath+"save", save, 200)
	cutover18(t, a)
	void := draftTarget(saved)
	void["requestId"], void["confirm"] = rand.Text(), true
	a.reader.call(t, draftPath+"void", void, 200)
	// 从原稿已作废的状态开始比对，查回执不应改变现状。
	before := legacyCounts18(t, a.fixture)
	for name, q := range map[string]object{"SavePersonnelDraft": save, "VoidPersonnelDraft": void} {
		read := object{"operation": name, "draft": q}
		a.checker.call(t, legacyLookup18, read, 403)
		out := a.reader.call(t, legacyLookup18, read, 200)
		if out["requestId"] != q["requestId"] || out["state"] != "VOID" || out["revisionId"] != row["revisionId"] || out["data"] != nil {
			t.Fatal("原号查询越界或返回了错误修订")
		}
	}
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("已作废的原稿再次发生写入")
	}
}

// TestPER0018DraftEdges 拒绝未来或零版本、读取中夹带确认和已送稿的再作废。
func TestPER0018DraftEdges(t *testing.T) {
	a := approvalSetup(t)
	saved := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	q := draftTarget(saved)
	cutover18(t, a)
	q["expectedVersion"] = "0"
	a.reader.call(t, draftPath+"read", q, 400)
	q["expectedVersion"] = "100"
	a.reader.call(t, draftPath+"read", q, 409)
	q["requestId"], q["confirm"] = rand.Text(), true
	a.reader.call(t, draftPath+"void", q, 409)
	delete(q, "requestId")
	q["expectedVersion"] = saved["version"]
	a.reader.call(t, draftPath+"read", q, 400)
	// 另一个合成服务在切换前已完成送审。
	t.Run("已送稿", checkSubmitted18)
}

// checkSubmitted18 已送审的旧件仅可走冻结单据办理。
func checkSubmitted18(t *testing.T) {
	t.Setenv(legacySwitch18, "")
	a := approvalSetup(t)
	saved := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	cutover18(t, a)
	q := draftTarget(saved)
	a.reader.call(t, draftPath+"read", q, 409)
	q["requestId"], q["confirm"] = rand.Text(), true
	a.reader.call(t, draftPath+"void", q, 409)
	held18(t, a)
}

// TestPER0018LookupIdentity 受理回查只认原选账和原绑定，撤权优先于摘要不符。
func TestPER0018LookupIdentity(t *testing.T) {
	a := legacyFixture18(t)
	q := draftCreate()
	a.reader.call(t, draftPath+"create", q, 200)
	cutover18(t, a)
	other := rosterBook(t, a)
	read := object{"operation": "CreatePersonnelDraft", "draft": q}
	f := a.reader
	f.call(t, legacyLookup18, read, 200)
	old := *f
	f.token = f.call(t, "books/select", object{"bookId": other}, 200)["access_token"].(string)
	old.call(t, legacyLookup18, read, 401)
	f.call(t, legacyLookup18, read, 403)
	f.token = f.call(t, "books/select", object{"bookId": fmt.Sprint(a.book.ID)}, 200)["access_token"].(string)
	f.call(t, legacyLookup18, read, 200)
}

// TestPER0018ReboundLookup 另开隔离账套，避免查阅人持有其他账套管理员资格影响重新直授。
func TestPER0018ReboundLookup(t *testing.T) {
	a := legacyFixture18(t)
	q := draftCreate()
	a.reader.call(t, draftPath+"create", q, 200)
	cutover18(t, a)
	f := a.reader
	read := object{"operation": "CreatePersonnelDraft", "draft": q}
	f.call(t, legacyLookup18, read, 200)
	rebindExportReader(t, a)
	// 旧登录因绑定代次变更失效，重新认证也不继承旧绑定直授。
	f.call(t, legacyLookup18, read, 401)
	checkRebound18(t, a, read, q)
}

// checkRebound18 核对新会话及重新直授后均不能取回旧绑定的受理。
func checkRebound18(t *testing.T, a *approvalEnv, read, q object) {
	t.Helper()
	f := perLoginHTTP(t, a.fixture, a.reader.login)
	f.call(t, legacyLookup18, read, 403)
	original := q["sourceKey"]
	q["sourceKey"] = "other"
	f.call(t, legacyLookup18, read, 403)
	q["sourceKey"] = original
	perDirect(t, a.fixture, payrollReaderID(t, a), "entry")
	f.token = f.call(t, "books/select", object{"bookId": fmt.Sprint(a.book.ID)}, 200)["access_token"].(string)
	f.call(t, legacyLookup18, read, 404)
}

// TestPER0018BlockedWithdraw 原指派已受阻时不得改派，只有原提交人可撤回且只释放一次。
func TestPER0018BlockedWithdraw(t *testing.T) {
	a := approvalSetup(t)
	officer := a.approvalAgent(t, "recover", "exception_return", "withdraw")
	out := a.submitApproval(t)
	a.revokeApproval(t)
	blocked := approvalConfirm(t, officer, approvalAction(out, "SUSPEND"))
	cutover18(t, a)
	officer = perLoginHTTP(t, a.fixture, officer.login)
	denied := officer.call(t, approvalPath+"preview", approvalAction(blocked, "REASSIGN"), 409)
	// 已受阻的旧单只能按允许的收尾操作处理，不得另开改派。
	if denied["reason"] != "PER_LEGACY_DISABLED" {
		t.Fatal("旧任务仍能启动改派")
	}
	q := approvalAction(blocked, "WITHDRAW")
	officer.call(t, approvalPath+"preview", q, 403)
	held18(t, a)
	approvalConfirm(t, a.reader, q)
	a.reader.call(t, approvalPath+"change", q, 200)
	a.released(t, "WITHDRAWN")
}

// legacyReady18 原经办、旧批准和唯一处置人，切换后由各自的新登录同账办理。
func legacyReady18(t *testing.T, arrival string) (*approvalEnv, *fixture, object) {
	t.Helper()
	a := approvalAt(t, func(items []object) []object {
		items[0]["objects"].([]object)[0]["key"] = "4001"
		return executionItems(items)
	}, "4001")
	officer := a.approvalAgent(t, "execute", "terminate")
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	spec["arrivalState"] = arrival
	authorizeOnboard(t, a, spec)
	cutover18(t, a)
	return a, perLoginHTTP(t, a.fixture, officer.login), out
}

// TestPER0018OldClose 批准单不得撤回，独立终止只处理已受阻、有证据且未生效的原指令。
func TestPER0018OldClose(t *testing.T) {
	a, officer, ready := legacyReady18(t, "CANCELLED")
	officer.call(t, approvalPath+"preview", endRequest(ready), 409)
	a.checker.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 403)
	a.reader.call(t, approvalPath+"preview", approvalAction(ready, "WITHDRAW"), 403)
	blocked := approvalConfirm(t, a.reader, entryAction(ready, "DISPATCH"))
	held18(t, a)
	a.reader.call(t, approvalPath+"preview", endRequest(blocked), 403)
	a.reader.call(t, approvalPath+"preview", entryAction(blocked, "DISPATCH"), 409)
	q := endRequest(blocked)
	done := approvalConfirm(t, officer, q)
	officer.call(t, approvalPath+"change", q, 200)
	officer.call(t, approvalPath+"preview", endRequest(done), 403)
	a.reader.call(t, approvalPath+"preview", entryAction(done, "REOPEN"), 409)
	checkClosed18(t, a)
}

// checkClosed18 关闭后仅原预占被释放，没有派发、重审或新任务池。
func checkClosed18(t *testing.T, a *approvalEnv) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	e := db.HcmExecution.Query().OnlyX(ctx)
	if e.State != "TERMINATED" || e.AttemptNo != 0 || e.EvidenceRef == nil || db.HcmPerSeat.Query().OnlyX(ctx).State != "RELEASED" ||
		db.HcmPerClaim.Query().OnlyX(ctx).State != "RELEASED" || db.HcmRevision.Query().CountX(ctx) != 1 || db.HcmPerTaskPool.Query().ExistX(ctx) {
		t.Fatal("旧指令未唯一关闭或产生额外写入")
	}
}

// TestPER0018OldEvidence 仅有未确认的到岗状态没有永久失效依据，处置人不能仅凭说明关闭。
func TestPER0018OldEvidence(t *testing.T) {
	a, officer, ready := legacyReady18(t, "PENDING")
	blocked := approvalConfirm(t, a.reader, entryAction(ready, "DISPATCH"))
	before := legacyCounts18(t, a.fixture)
	denied := officer.call(t, approvalPath+"preview", endRequest(blocked), 403)
	held18(t, a)
	// 原事务回滚后只追加一条拒绝审计，不应出现新的处置命令或占用变更。
	before[1]++
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	reject := db.HcmEvent.Query().Where(hcmevent.EventCode("WF_DENIED"), hcmevent.Outcome("DENIED")).OnlyX(ctx)
	if reject.ReasonCode == nil || *reject.ReasonCode != "WORKFLOW_FORBIDDEN" || string(reject.Details) != "{}" {
		t.Fatal("拒绝审计缺失或携带明文")
	}
	if denied["reason"] != "PER_FORBIDDEN" || blocked["execution"] != "BLOCKED" || !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("缺少独立证据的原单发生变化")
	}
}

// TestPER0018NoOwner 旧指令没有有效承接人时，独立操作权仍不能推定承接资格。
func TestPER0018NoOwner(t *testing.T) {
	a, officer, ready := legacyReady18(t, "ARRIVED")
	editorAction(t, a.fixture, a.executionOwner(t), "DISABLE")
	a.reader.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 401)
	blocked := approvalConfirm(t, officer, entryAction(ready, "DISPATCH"))
	if blocked["issue"] != "PER_INITIATOR" || blocked["execution"] != "BLOCKED" {
		t.Fatal("无登记的原指派被新池或独立处置权替代")
	}
	officer.call(t, approvalPath+"preview", endRequest(blocked), 403)
	noOnboard(t, a)
}

// TestPER0018OldFrozen 缺少冻结材料时不投递，也不能利用暂时缺件关单。
func TestPER0018OldFrozen(t *testing.T) {
	a, officer, ready := legacyReady18(t, "ARRIVED")
	removeEntryMaterial(t)
	blocked := approvalConfirm(t, a.reader, entryAction(ready, "DISPATCH"))
	if blocked["execution"] != "BLOCKED" || blocked["issue"] != "PER_FROZEN" {
		t.Fatal("原件缺失后未按冻结依据阻断", blocked["execution"], blocked["issue"])
	}
	officer.call(t, approvalPath+"preview", endRequest(blocked), 403)
	noOnboard(t, a)
}

// TestPER0018OldChecking 旧在途原号只能回查，真实服务恢复后采信原尝试，迟到成功后不能关闭。
func TestPER0018OldChecking(t *testing.T) {
	a, officer, p := executionActors(t)
	ready := executionReady(t, a)
	pending := approvalConfirm(t, a.reader, entryAction(ready, "DISPATCH"))
	cutover18(t, a)
	officer = perLoginHTTP(t, a.fixture, officer.login)
	p.install(a.reader)
	p.install(officer)
	officer.call(t, approvalPath+"preview", endRequest(pending), 409)
	// 结果尚未查明时禁止再次派发，原预约必须继续保留。
	a.reader.call(t, approvalPath+"preview", entryAction(pending, "DISPATCH"), 409)
	held18(t, a)
	p.outcome = "APPLIED"
	got := approvalConfirm(t, a.reader, entryAction(pending, "CHECK"))
	officer.call(t, approvalPath+"preview", endRequest(got), 403)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if got["execution"] != "APPLIED" || len(p.calls) != 2 || p.calls[1].Mode != "CHECK" || p.calls[1].Identity != p.calls[0].Identity ||
		db.HcmPerSeat.Query().OnlyX(ctx).State == "RELEASED" || db.HcmPerClaim.Query().OnlyX(ctx).State != "APPLIED" {
		t.Fatal("原在途执行被重派或成后被关")
	}
}
