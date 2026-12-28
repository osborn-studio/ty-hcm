// 消息只记来源待核日，核实或失效追加事实，未核清不得按未入职或独立终止处理。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0042ArrivalMessageSources 多条消息并存且均不写入实际到岗日，回读保留消息所指业务日。
func TestPER0042ArrivalMessageSources(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.enableArrival42(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	first := a.arrival42(t, "message", a.messageBody42(day, "77"), 200)
	second := a.arrival42(t, "message", a.messageBody42(day, "78"), 200)
	require.NotEqual(t, first["arrivalId"], second["arrivalId"])
	a.checkMessage42(t, first, day)
	a.checkMessageRows42(t, day)
	detail := a.detail42(t, 200)
	require.Equal(t, "MESSAGE", detail["state"])
	require.Empty(t, detail["actualDay"])
	require.Len(t, detail["facts"], 2)
	// 每条消息事实都不带实际日，只保留消息所指业务日。
	for _, raw := range detail["facts"].([]any) {
		fact := raw.(map[string]any)
		require.Equal(t, "MESSAGE", fact["kind"])
		require.Empty(t, fact["actualDay"])
		require.Equal(t, day, fact["reportedDay"])
	}
}

// TestPER0042ArrivalMessageBlocksClose 未核实的消息阻断未入职与独立终止，失效核实后才按真实结果办理。
func TestPER0042ArrivalMessageBlocksClose(t *testing.T) {
	x, a := approved0043(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	origin, blocked := a.pendingMessageBlocked43(t, day)
	q := endRequest(blocked)
	q["reason"] = "原经办绑定结束，核实消息后终止"
	a.checker.call(t, approvalPath+"preview", q, 409)
	// 核实消息失效后，独立终止按真实未到办理。
	a.verifyAs42(t, a.checker, verify42Case{fmt.Sprint(origin.ID), "INVALID", "门店核实消息所述本人未到", 200})
	a.checkVerifyFact42(t, origin)
	blocked["version"] = fmt.Sprint(a.currentVersion42(t))
	x.closed0043(t, a, q)
	require.Equal(t, "ABSENT", x.stopProof0043(t, a)["state"])
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, 1, db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind("MESSAGE")).CountX(ctx))
	require.Equal(t, 1, db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind("INVALID")).CountX(ctx))
}

// pendingMessageBlocked43 登记未核消息后未入职预览被拒，再以原绑定结束登记受阻并保留独立终止许可。
func (a *registeredExecution) pendingMessageBlocked43(t *testing.T, day string) (*ent.HcmPerArrival, object) {
	t.Helper()
	msg := a.arrival42(t, "message", a.messageBody42(day, "79"), 200)
	require.Equal(t, "MESSAGE", msg["state"])
	require.Empty(t, msg["actualDay"])
	require.Equal(t, day, msg["reportedDay"])
	// 先登记未入职原因，核实前预览必须拒绝。
	noShow := cancel0017(a.ready, "NO_SHOW")
	noShow["reason"] = "联系本人核实未到"
	a.officer.call(t, approvalPath+"preview", noShow, 409)
	return a.arrivalRow42(t, msg), a.blockArrivalMessage43(t)
}

// TestPER0042ArrivalMessageBlocksNoShowWrite 预览通过后才登记的消息仍阻断未入职写入，旧预览凭据不能绕过核实。
func TestPER0042ArrivalMessageBlocksNoShowWrite(t *testing.T) {
	a, q := waiting43(t, "PENDING")
	// 消息登记前可以取得未入职的预览凭据。
	preview := a.officer.call(t, approvalPath+"preview", q, 200)
	day := a.before.BusinessDate.Format(time.DateOnly)
	a.enableArrival42(t)
	msg := a.arrival42(t, "message", a.messageBody42(day, "90"), 200)
	require.Equal(t, "MESSAGE", msg["state"])
	// 消息登记后用旧凭据写入未入职必须拒绝，重新预览也不放行。
	q["proof"], q["requestId"] = preview["proof"], rand.Text()
	a.officer.call(t, approvalPath+"change", q, 409)
	delete(q, "proof")
	delete(q, "requestId")
	a.officer.call(t, approvalPath+"preview", q, 409)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	require.Zero(t, db.HcmPerArrival.Query().Where(hcmperarrival.Kind("NO_SHOW")).CountX(ctx))
	require.Zero(t, db.HcmPerDecision.Query().Where(hcmperdecision.RevisionID(a.docket.RevisionID)).CountX(ctx))
}

// TestPER0042ArrivalReportInspectVerifiesMessage 已有正式报到加亲自查验时，该查验即核实消息，独立终止不再被消息阻断。
func TestPER0042ArrivalReportInspectVerifiesMessage(t *testing.T) {
	x, a := approved0043(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	a.arrival42(t, "message", a.messageBody42(day, "80"), 200)
	report := a.report42(t, day, "83")
	a.inspect42(t, report["arrivalId"].(string), 200)
	blocked := a.blockArrivalMessage43(t)
	q := endRequest(blocked)
	q["reason"] = "正式报到并亲验后原经办绑定结束"
	x.closed0043(t, a, q)
	stop := x.stopProof0043(t, a)
	require.Equal(t, "REPORT", stop["state"])
	require.Equal(t, 1, x.db.Client.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind("MESSAGE")).CountX(x.ctx))
	require.Zero(t, x.db.Client.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.KindIn("VERIFY", "INVALID")).CountX(x.ctx))
}

// TestPER0042ArrivalVerifyValidStillBlocksClose 核实消息属实后仍不得按未到确认。
func TestPER0042ArrivalVerifyValidStillBlocksClose(t *testing.T) {
	a, q := waiting43(t, "PENDING")
	day := a.before.BusinessDate.Format(time.DateOnly)
	a.enableArrival42(t)
	reasonVault0016(t, a.reader)
	msg := a.arrival42(t, "message", a.messageBody42(day, "81"), 200)
	a.verify42(t, verify42Case{msg["arrivalId"].(string), "VERIFY", "门店核实消息属实且本人已到", 200})
	a.officer.call(t, approvalPath+"preview", q, 409)
}

// TestPER0042ArrivalVerifiedMessageStop 已来消息核实属实后补报到亲验，仍可受阻后独立终止。
func TestPER0042ArrivalVerifiedMessageStop(t *testing.T) {
	x, a := approved0043(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	msg := a.arrival42(t, "message", a.messageBody42(day, "82"), 200)
	a.verify42(t, verify42Case{msg["arrivalId"].(string), "VERIFY", "门店核实本人已到", 200})
	a.officer.call(t, approvalPath+"preview", cancel0017(a.ready, "NO_SHOW"), 409)
	report := a.report42(t, day, "84")
	a.inspect42(t, report["arrivalId"].(string), 200)
	x.closeVerified42(t, a, report)
}

// TestPER0042ArrivalVerifiedIssueStop 资料确有错只能受阻后独立终止，不得确认或报未入职。
func TestPER0042ArrivalVerifiedIssueStop(t *testing.T) {
	for _, kind := range []string{"OBJECTION", "MISMATCH"} {
		t.Run(kind, func(t *testing.T) {
			x, a := approved0043(t)
			report := a.report42(t, a.before.BusinessDate.Format(time.DateOnly), "85")
			a.inspect42(t, report["arrivalId"].(string), 200)
			issue := a.arrival42(t, "objection", a.objectionBody42(t, kind, "证件号码有误"), 200)
			a.verify42(t, verify42Case{issue["arrivalId"].(string), "VERIFY", "核实证件号码确有误", 200})
			// 亲验不能覆盖属实的资料错误。
			a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
			a.officer.call(t, approvalPath+"preview", cancel0017(a.ready, "NO_SHOW"), 409)
			x.closeVerified42(t, a, report)
		})
	}
}

// closeVerified42 经独立处置人终止，关单证据沿用报到和当天出勤交接。
func (x *formal0037) closeVerified42(t *testing.T, a *registeredExecution, report object) {
	t.Helper()
	row := a.arrivalRow42(t, report)
	handoff := x.attendance0043(t, a, row)
	q := endRequest(a.blockArrivalMessage43(t))
	q["reason"] = "资料需修改且原经办绑定永久结束，终止重审"
	x.closed0043(t, a, q)
	stop := x.stopProof0043(t, a)
	require.Equal(t, "REPORT", stop["state"])
	require.EqualValues(t, row.ID, stop["report"])
	require.EqualValues(t, handoff, stop["handoff"])
}

// TestPER0042ArrivalVerifyGuards 核实只接受已有消息、合法结果和受控原因。
func TestPER0042ArrivalVerifyGuards(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.enableArrival42(t)
	reasonVault0016(t, a.reader)
	day := a.before.BusinessDate.Format(time.DateOnly)
	msg := a.arrival42(t, "message", a.messageBody42(day, "82"), 200)
	id := msg["arrivalId"].(string)
	a.verify42(t, verify42Case{"999999", "INVALID", "不存在的消息", 409})
	a.verify42(t, verify42Case{id, "OTHER", "非法结果", 400})
	a.verify42(t, verify42Case{id, "INVALID", "", 400})
	a.verify42(t, verify42Case{id, "INVALID", "核实未到", 200})
	a.verify42(t, verify42Case{id, "VERIFY", "重复核实", 409})
}

// checkVerifyFact42 失效结论是追加的一行，指向原消息并沿用同一报到键，原消息行不被改写。
func (a *registeredExecution) checkVerifyFact42(t *testing.T, origin *ent.HcmPerArrival) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 原消息行保持登记时的引用、登记人和时刻。
	kept := db.HcmPerArrival.GetX(ctx, origin.ID)
	require.Equal(t, origin.ProofRef, kept.ProofRef)
	require.Equal(t, origin.ActorKey, kept.ActorKey)
	require.Equal(t, origin.CreatedAt, kept.CreatedAt)
	require.Nil(t, kept.ActualDay)
	// 失效结论是另一行，指向原消息且不早于消息登记。
	resolved := db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind("INVALID")).OnlyX(ctx)
	require.NotEqual(t, kept.ID, resolved.ID)
	require.Equal(t, kept.ID, *resolved.PriorID)
	require.Equal(t, kept.EpisodeKey, resolved.EpisodeKey)
	require.Nil(t, resolved.ActualDay)
	require.False(t, resolved.CreatedAt.Before(kept.CreatedAt))
	a.checkVerifyBasis42(t, kept, resolved)
}

// checkVerifyBasis42 核实人由本行登记人与核实命令共同留痕，依据按该命令密封保存。
func (a *registeredExecution) checkVerifyBasis42(t *testing.T, origin, resolved *ent.HcmPerArrival) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 核实人是登记消息以外的另一身份，事实行与核实命令各自留痕。
	require.NotEmpty(t, resolved.ActorKey)
	require.NotEqual(t, origin.ActorKey, resolved.ActorKey)
	require.NotZero(t, resolved.MemberID)
	command := db.HcmCommand.GetX(ctx, resolved.CommandID)
	require.Equal(t, resolved.TenantID, command.TenantID)
	basis := db.HcmPerSecret.GetX(ctx, *resolved.ReasonRef)
	require.Equal(t, "DECISION_REASON", basis.Item)
	require.Equal(t, resolved.CommandID, *basis.CommandID)
	require.NotNil(t, basis.Cipher)
	a.checkVerifyReply42(t, resolved)
}

// checkVerifyReply42 有核实权的身份回读到失效结果、核实人和时刻，原消息事实保持原样。
func (a *registeredExecution) checkVerifyReply42(t *testing.T, resolved *ent.HcmPerArrival) {
	t.Helper()
	detail := a.checker.call(t, arrivalPath42+"detail", object{"caseId": fmt.Sprint(a.docket.CaseID)}, 200)
	facts := map[string]object{}
	for _, raw := range detail["facts"].([]any) {
		fact := raw.(map[string]any)
		facts[fact["kind"].(string)] = fact
	}
	require.Equal(t, "INVALID", facts["INVALID"]["result"])
	require.Equal(t, resolved.ActorKey, facts["INVALID"]["actor"])
	require.Equal(t, resolved.CreatedAt.UTC().Format(time.RFC3339Nano), facts["INVALID"]["recordedAt"])
	require.Empty(t, facts["MESSAGE"]["actualDay"])
}

// checkMessageRows42 核对库内多条消息均无实际日、无人员号额和跟进。
func (a *registeredExecution) checkMessageRows42(t *testing.T, day string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind("MESSAGE")).Order(hcmperarrival.ByID()).AllX(ctx)
	require.Len(t, rows, 2)
	for _, row := range rows {
		require.Nil(t, row.ActualDay)
		require.NotEmpty(t, row.ProofRef)
	}
	require.Zero(t, db.HcmPerEmployment.Query().CountX(ctx))
	require.Zero(t, db.HcmPerFollowup.Query().CountX(ctx))
}

// verify42Case 核实/失效请求的编号、结果、说明和期望状态码。
type verify42Case struct {
	ID     string // 原消息编号
	Result string // VERIFY 或 INVALID
	Reason string // 核实依据
	Want   int    // 期望 HTTP 状态码
}

// verify42 以原经办身份调用核实/失效入口并核对状态码。
func (a *registeredExecution) verify42(t *testing.T, q verify42Case) object {
	t.Helper()
	return a.verifyAs42(t, a.reader, q)
}

// verifyAs42 以指定有核实或处置权的身份调用核实/失效入口。
func (a *registeredExecution) verifyAs42(t *testing.T, who *fixture, q verify42Case) object {
	t.Helper()
	body := object{"caseId": fmt.Sprint(a.docket.CaseID), "arrivalId": q.ID, "expectedVersion": fmt.Sprint(a.currentVersion42(t)),
		"result": q.Result, "reason": q.Reason, "requestId": rand.Text()}
	code, out := postAs42(t, who, "verify", body)
	require.Equal(t, q.Want, code, out)
	return out
}

// blockArrivalMessage43 以原绑定结束登记受阻，并保留独立终止许可。
func (a *registeredExecution) blockArrivalMessage43(t *testing.T) object {
	t.Helper()
	perDirect(t, a.fixture, a.account, "terminate")
	reasonVault0016(t, a.checker)
	if a.officer == a.reader {
		a.officer = a.approvalAgent(t, "execute", "entry")
	}
	a.closeBinding16(t)
	blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	require.Equal(t, "BLOCKED", blocked["execution"])
	return blocked
}

// TestPER0042ArrivalLateMessage 亲验只涵盖此前的消息与后来同日消息，迟到异日消息须单独核实。
func TestPER0042ArrivalLateMessage(t *testing.T) {
	x, a := approved0043(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	other := a.before.BusinessDate.AddDate(0, 0, -1).Format(time.DateOnly)
	before := a.arrival42(t, "message", a.messageBody42(other, "亲验前消息"), 200)
	a.inspect42(t, a.report42(t, day, "正式报到")["arrivalId"].(string), 200)
	same := a.arrival42(t, "message", a.messageBody42(day, "同日补报"), 200)
	// 已覆盖的消息不能重复核实，也不阻断确认。
	for _, msg := range []object{before, same} {
		a.verify42(t, verify42Case{msg["arrivalId"].(string), "INVALID", "重复核实", 409})
	}
	a.reader.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 200)
	late := a.arrival42(t, "message", a.messageBody42(other, "另一日到店"), 200)
	a.reader.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
	// 受阻后也须先核清差异，保留原报到及交接。
	q := endRequest(a.blockArrivalMessage43(t))
	a.checker.call(t, approvalPath+"preview", q, 409)
	a.verifyAs42(t, a.checker, verify42Case{late["arrivalId"].(string), "INVALID", "门店复核日期误记", 200})
	x.closed0043(t, a, q)
	require.Equal(t, "REPORT", x.stopProof0043(t, a)["state"])
}
