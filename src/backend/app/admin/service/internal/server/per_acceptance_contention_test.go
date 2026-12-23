// P12 以同一雇佣的真实调店和离职草稿验证送审冲突保护。
package server_test

import (
	"net/http/httptest"
	"strconv"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/pkg/entgo/viewer"
)

// perContentionResult 保留每张原单的并发响应，便于识别实际获胜方。
type perContentionResult struct {
	action object // 已携带独立预览证明的原始命令
	code   int    // 真实回环 HTTP 状态码
	reply  object // 服务端业务回执或冲突原因
}

// perContentionBasis 固定并发前真实入职形成的来源、执行和生效依据。
type perContentionBasis struct {
	claim     *ent.HcmPerClaim  // 原入职的已采用来源登记
	execution *ent.HcmExecution // 原入职的唯一执行指令
	effect    *ent.HcmPerEffect // 原入职的已生效结果
}

// perContentionSetup 在调店共享装配中补充独立离职目录和有效规则。
func perContentionSetup(t *testing.T) *transferEnv {
	t.Helper()
	a := setupTransferItems(t, true, func(rows []object) []object { return addExitItems(transferItems(rows)) })
	a.allowPeriod(t, "", "")
	a.transferGrant(t, a.userID, "exit", "a")
	a.transferGrant(t, a.account, "exit_approve", "a")
	// 调店规则由共享装配发布，离职规则在此独立发布。
	rule := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	a.call(t, exitPath+"publish", rule, 200)
	return a
}

// TestPERAcceptanceP12TransferExit 两份合法预览同时确认时只能受理一张原单。
func TestPERAcceptanceP12TransferExit(t *testing.T) {
	a := perContentionSetup(t)
	before := perContentionBefore(t, a)
	transfer := a.reader.call(t, transferPath+"create", a.source(t, "co1", a.day), 200)
	exit := a.reader.call(t, exitPath+"create", a.exitSource(t, exitList()), 200)
	// 两张真实草稿均在无在途单时独立预览并取得证明。
	first := pendingAction(t, a.reader, approvalAction(transfer, "SUBMIT"))
	second := pendingAction(t, a.reader, approvalAction(exit, "SUBMIT"))
	got := perContentionRun(t, a.reader, first, second)
	perContentionVerify(t, a, got, before)
}

// perContentionRun 通过两个独立回环请求同时提交真实证明。
func perContentionRun(t *testing.T, f *fixture, first, second object) [2]perContentionResult {
	t.Helper()
	srv := httptest.NewServer(f.http)
	defer srv.Close()
	start := make(chan struct{})
	results := make(chan perContentionResult, 2)
	// 两个请求等待同一开始信号后立即提交。
	run := func(q object) {
		<-start
		code, reply := personnelPost(srv, f.token, approvalPath+"change", q)
		results <- perContentionResult{action: q, code: code, reply: reply}
	}
	go run(first)
	go run(second)
	close(start)
	return [2]perContentionResult{<-results, <-results}
}

// perContentionWinner 只接受一次成功和一次明确业务冲突。
func perContentionWinner(t *testing.T, got [2]perContentionResult) (perContentionResult, perContentionResult) {
	t.Helper()
	first, second := got[0], got[1]
	if second.code == 200 {
		first, second = second, first
	}
	if first.code != 200 || second.code != 409 || second.reply["reason"] != "PER_CONFLICT" {
		t.Fatalf("并发送审应为一次成功和一次冲突，实际 %d、%d，原因 %v", first.code, second.code, second.reply["reason"])
	}
	return first, second
}

// perContentionVerify 分别人单状态、在途记录和正式事实核对竞争结果。
func perContentionVerify(t *testing.T, a *transferEnv, got [2]perContentionResult, before perContentionBasis) {
	t.Helper()
	winner, loser := perContentionWinner(t, got)
	revisions := perContentionStates(t, a, winner, loser)
	perContentionClaims(t, a, before, revisions)
	perContentionNoEffect(t, a, before)
}

// perContentionBefore 固定真实入职已采用登记及其执行、生效关联。
func perContentionBefore(t *testing.T, a *transferEnv) perContentionBasis {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	claim := db.HcmPerClaim.Query().OnlyX(ctx)
	execution := db.HcmExecution.Query().OnlyX(ctx)
	effect := db.HcmPerEffect.Query().OnlyX(ctx)
	// 三项原依据必须共同回指同一入职修订和执行。
	if claim.State != "APPLIED" || claim.SourceKind != "ENTRY" || execution.State != "APPLIED" ||
		claim.RevisionID != execution.RevisionID || claim.RevisionID != effect.RevisionID || effect.ExecutionID != execution.ID {
		t.Fatal("原入职来源、执行或生效依据不一致")
	}
	return perContentionBasis{claim: claim, execution: execution, effect: effect}
}

// perContentionStates 回读获胜和受阻原单，排除双成功或双失败。
func perContentionStates(t *testing.T, a *transferEnv, winner, loser perContentionResult) [2]*ent.HcmRevision {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	winCase := perContentionCaseID(t, winner.action)
	loseCase := perContentionCaseID(t, loser.action)
	win := db.HcmRevision.Query().Where(hcmrevision.CaseID(winCase)).OnlyX(ctx)
	lose := db.HcmRevision.Query().Where(hcmrevision.CaseID(loseCase)).OnlyX(ctx)
	if winCase == loseCase || win.ApprovalState != "PENDING" || lose.ApprovalState != "DRAFT" {
		t.Fatal("调店与离职原单未形成唯一受理结果")
	}
	// 只有获胜修订推进版本，另一张草稿保持原状态。
	if win.Version != 2 || lose.Version != 1 || winner.reply["state"] != "PENDING" {
		t.Fatal("受阻请求推进了原单或成功回执不符")
	}
	if win.FormKey == lose.FormKey || (win.FormKey != "transfer" && win.FormKey != "exit") {
		t.Fatal("并发请求不是一张真实调店单和一张真实离职单")
	}
	return [2]*ent.HcmRevision{win, lose}
}

// perContentionCaseID 将 ProtoJSON 的 64 位原单标识无损转为存储主键。
func perContentionCaseID(t *testing.T, action object) int64 {
	t.Helper()
	raw, ok := action["caseId"].(string)
	if !ok {
		t.Fatalf("原单标识必须是字符串，实际 %T", action["caseId"])
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		t.Fatalf("原单标识不是正的 64 位十进制整数：%q，错误 %v", raw, err)
	}
	return id
}

// perContentionClaims 原入职登记不变，只有实际获胜修订新增唯一在途。
func perContentionClaims(t *testing.T, a *transferEnv, before perContentionBasis, revisions [2]*ent.HcmRevision) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	claims := db.HcmPerClaim.Query().AllX(ctx)
	open := db.HcmPerClaim.Query().Where(hcmperclaim.State("OPEN")).AllX(ctx)
	kind := "EXIT"
	if revisions[0].FormKey == "transfer" {
		kind = "TRANSFER"
	}
	perContentionOriginalClaim(t, a, before)
	// 总数仅含原入职和获胜方，且获胜方使用对应业务类别。
	if len(claims) != 2 || len(open) != 1 || open[0].ID == before.claim.ID ||
		open[0].RevisionID != revisions[0].ID || open[0].SourceKind != kind {
		t.Fatal("在途记录不唯一或未关联实际获胜原单")
	}
	if db.HcmPerClaim.Query().Where(hcmperclaim.RevisionID(revisions[1].ID)).CountX(ctx) != 0 {
		t.Fatal("受阻请求残留了来源登记")
	}
}

// perContentionOriginalClaim 原入职的已采用登记及其修订指向保持不变。
func perContentionOriginalClaim(t *testing.T, a *transferEnv, before perContentionBasis) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	claim := db.HcmPerClaim.Query().Where(hcmperclaim.ID(before.claim.ID)).OnlyX(ctx)
	if claim.State != "APPLIED" || claim.SourceKind != "ENTRY" || claim.RevisionID != before.claim.RevisionID {
		t.Fatal("原入职来源登记或修订指向发生变化")
	}
}

// perContentionNoEffect 原任职和原入职执行、生效依据均保持不变。
func perContentionNoEffect(t *testing.T, a *transferEnv, before perContentionBasis) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	segment := db.HcmPerSegment.Query().OnlyX(ctx)
	execution := db.HcmExecution.Query().OnlyX(ctx)
	effect := db.HcmPerEffect.Query().OnlyX(ctx)
	if job.ValidUntil != nil || job.ExitRef != nil || segment.ValidUntil != nil || segment.OrgID != 4001 {
		t.Fatal("送审竞争提前截止或调换了正式任职")
	}
	// 唯一执行和生效仍须是原入职记录及其修订关联。
	if execution.ID != before.execution.ID || execution.RevisionID != before.execution.RevisionID || execution.State != before.execution.State {
		t.Fatal("送审竞争新增或改写了执行记录")
	}
	if effect.ID != before.effect.ID || effect.RevisionID != before.effect.RevisionID || effect.ExecutionID != before.effect.ExecutionID {
		t.Fatal("送审竞争新增或改写了生效记录")
	}
}
