// 到岗入口先按当前身份重验权限并查原请求回执，只有新请求才检查单据是否仍开放。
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

// TestPER0042ArrivalReplayClosedWindow 生效关窗后，同请求仍按原身份返回原回执，新请求才被拒绝。
func TestPER0042ArrivalReplayClosedWindow(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	day := a.before.BusinessDate.Format(time.DateOnly)
	perDirect(t, a.fixture, a.account, "execute")
	reportReq := a.reportBody42(day, "84")
	report := a.officerArrival42(t, "report", reportReq)
	inspectReq := arrivalInspectBody42(t, a, report["arrivalId"].(string))
	inspected := a.officerArrival42(t, "inspect", inspectReq)
	a.applyOnce16(t)
	// 原请求关窗后重放只回原事实，不校验已经推进的页面版本。
	again := a.officerArrival42(t, "report", reportReq)
	require.Equal(t, report["arrivalId"], again["arrivalId"])
	require.Equal(t, "REPORTED", again["state"])
	visit := a.officerArrival42(t, "inspect", inspectReq)
	require.Equal(t, inspected["arrivalId"], visit["arrivalId"])
	require.Equal(t, "INSPECTED", visit["state"])
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, 2, db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID)).CountX(ctx))
	// 换请求号的新请求仍须检查单据是否开放。
	code, out := postAs42(t, a.officer, "message", a.messageBody42(day, "85"))
	require.Equal(t, 409, code, out)
}

// TestPER0042ArrivalReplayRevalidatesIdentity 原请求重放前仍须按当前身份重验权限，不同身份或撤权不得回显原结果。
func TestPER0042ArrivalReplayRevalidatesIdentity(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	day := a.before.BusinessDate.Format(time.DateOnly)
	perDirect(t, a.fixture, a.account, "execute")
	reportReq := a.reportBody42(day, "86")
	report := a.officerArrival42(t, "report", reportReq)
	a.officerArrival42(t, "inspect", arrivalInspectBody42(t, a, report["arrivalId"].(string)))
	a.applyOnce16(t)
	// 另一无到岗执行权的身份即使复用同一请求号也先被权限拒绝。
	code, out := postAs42(t, a.reader, "report", reportReq)
	require.Equal(t, 403, code, out)
	// 原检视人仍可重放自己的原请求。
	again := a.officerArrival42(t, "report", reportReq)
	require.Equal(t, report["arrivalId"], again["arrivalId"])
}

// TestPER0042ArrivalReplayBlocked 执行受阻后同请求仍返回原回执，换请求号的新请求才被单据状态拒绝。
func TestPER0042ArrivalReplayBlocked(t *testing.T) {
	x, a := approved0043(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	reportReq := a.reportBody42(day, "87")
	report := a.arrival42(t, "report", reportReq, 200)
	inspectReq := arrivalInspectBody42(t, a, report["arrivalId"].(string))
	inspected := a.arrival42(t, "inspect", inspectReq, 200)
	messageReq := a.messageBody42(day, "88")
	message := a.arrival42(t, "message", messageReq, 200)
	arrivalLock44(t, x, a, day)
	require.Equal(t, "BLOCKED", approvalConfirm(t, a.reader, entryAction(a.ready, "BLOCK"))["execution"])
	// 受阻后原请求重放仍回原事实，不因执行不再 READY 而冲突。
	a.checkBlockedReplay42(t, "report", reportReq, report)
	a.checkBlockedReplay42(t, "inspect", inspectReq, inspected)
	a.checkBlockedReplay42(t, "message", messageReq, message)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, 3, db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID)).CountX(ctx))
	// 换请求号的新请求仍按受阻状态拒绝。
	code, out := postAs42(t, a.reader, "message", a.messageBody42(day, "89"))
	require.Equal(t, 409, code, out)
}

// checkBlockedReplay42 受阻后按原请求体重放，回执的事实编号与状态须与原受理一致。
func (a *registeredExecution) checkBlockedReplay42(t *testing.T, action string, body, want object) {
	t.Helper()
	again := a.arrival42(t, action, body, 200)
	require.Equal(t, want["arrivalId"], again["arrivalId"])
	require.Equal(t, want["state"], again["state"])
}

// arrivalInspectBody42 构造指定报到事实的现场亲验请求体。
func arrivalInspectBody42(t *testing.T, a *registeredExecution, id string) object {
	t.Helper()
	return object{"caseId": fmt.Sprint(a.docket.CaseID), "arrivalId": id, "expectedVersion": fmt.Sprint(a.currentVersion42(t)),
		"personSeen": true, "originalSeen": true, "match": true, "requestId": rand.Text()}
}
