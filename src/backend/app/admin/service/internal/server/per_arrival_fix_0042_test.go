// 消息只记来源待核日，核实或失效追加事实，未核清不得按未入职或独立终止处理。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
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
	msg := a.arrival42(t, "message", a.messageBody42(day, "79"), 200)
	require.Equal(t, "MESSAGE", msg["state"])
	require.Empty(t, msg["actualDay"])
	require.Equal(t, day, msg["reportedDay"])
	// 先登记未入职原因，核实前预览必须拒绝。
	noShow := cancel0017(a.ready, "NO_SHOW")
	noShow["reason"] = "联系本人核实未到"
	a.officer.call(t, approvalPath+"preview", noShow, 409)
	blocked := a.blockArrivalMessage43(t)
	q := endRequest(blocked)
	q["reason"] = "原经办绑定结束，核实消息后终止"
	a.checker.call(t, approvalPath+"preview", q, 409)
	// 核实消息失效后，独立终止按真实未到办理。
	a.verifyAs42(t, a.checker, verify42Case{msg["arrivalId"].(string), "INVALID", "门店核实消息所述本人未到", 200})
	blocked["version"] = fmt.Sprint(a.currentVersion42(t))
	x.closed0043(t, a, q)
	require.Equal(t, "ABSENT", x.stopProof0043(t, a)["state"])
	require.Equal(t, 1, x.db.Client.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind("MESSAGE")).CountX(x.ctx))
	require.Equal(t, 1, x.db.Client.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind("INVALID")).CountX(x.ctx))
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

// TestPER0042ArrivalVerifyValidStillBlocksClose 核实消息属实后仍不得按未到确认或终止。
func TestPER0042ArrivalVerifyValidStillBlocksClose(t *testing.T) {
	a, q := waiting43(t, "PENDING")
	day := a.before.BusinessDate.Format(time.DateOnly)
	a.enableArrival42(t)
	reasonVault0016(t, a.reader)
	msg := a.arrival42(t, "message", a.messageBody42(day, "81"), 200)
	a.verify42(t, verify42Case{msg["arrivalId"].(string), "VERIFY", "门店核实消息属实且本人已到", 200})
	a.officer.call(t, approvalPath+"preview", q, 409)
	blocked := a.blockArrivalMessage43(t)
	a.checker.call(t, approvalPath+"preview", endRequest(blocked), 409)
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
