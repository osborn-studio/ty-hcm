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

// arrivalInspectBody42 构造指定报到事实的现场亲验请求体。
func arrivalInspectBody42(t *testing.T, a *registeredExecution, id string) object {
	t.Helper()
	return object{"caseId": fmt.Sprint(a.docket.CaseID), "arrivalId": id, "expectedVersion": fmt.Sprint(a.currentVersion42(t)),
		"personSeen": true, "originalSeen": true, "match": true, "requestId": rand.Text()}
}
