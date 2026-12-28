// 门店记录编号只作文字说明，来源引用由服务端按原单、门店、登记人和时间生成。
package server_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0042ArrivalControlledSource 页面来源文本可作说明但不成为证据，各事实使用不同服务端受控引用。
func TestPER0042ArrivalControlledSource(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.enableArrival42(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	reportNote := "门店登记簿 A-17 手写"
	report := a.arrival42(t, "report", a.reportBody42(day, reportNote), 200)
	a.inspect42(t, report["arrivalId"].(string), 200)
	a.checkSourceRefs42(t, reportNote)
	messageNote := "门店电话记录 B-2"
	message := a.arrival42(t, "message", a.messageBody42(day, messageNote), 200)
	require.Equal(t, "MESSAGE", message["kind"])
	a.checkMessageSource42(t, messageNote)
	detail := a.detail42(t, 200)
	a.checkDetailRefs42(t, detail)
}

// checkSourceRefs42 核对报到与亲验的受控引用不是页面文字且各自不同。
func (a *registeredExecution) checkSourceRefs42(t *testing.T, note string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.KindIn("REPORT", "INSPECT")).Order(hcmperarrival.ByID()).AllX(ctx)
	require.Len(t, rows, 2)
	require.NotEqual(t, rows[0].ProofRef, rows[1].ProofRef)
	for _, row := range rows {
		require.True(t, strings.HasPrefix(row.ProofRef, "arr:"))
		require.NotContains(t, row.ProofRef, note)
		require.Contains(t, row.ProofRef, fmt.Sprintf(":%d:", a.docket.CaseID))
		require.Contains(t, row.ProofRef, fmt.Sprintf(":%d:", a.docket.OrgID))
	}
	// 页面文字只留在系统事件说明中，不作事实连接或判重依据。
	event := db.HcmEvent.Query().Where(hcmevent.CommandID(rows[0].CommandID)).OnlyX(ctx)
	require.Contains(t, string(event.Details), note)
}

// checkMessageSource42 核对消息来源同样使用受控引用，页面文字只进说明。
func (a *registeredExecution) checkMessageSource42(t *testing.T, note string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind("MESSAGE")).OnlyX(ctx)
	require.True(t, strings.HasPrefix(row.ProofRef, "arr:"))
	require.NotContains(t, row.ProofRef, note)
	event := db.HcmEvent.Query().Where(hcmevent.CommandID(row.CommandID)).OnlyX(ctx)
	require.Contains(t, string(event.Details), note)
}

// checkDetailRefs42 回读引用与服务端受控引用一致，不返回页面来源文字作为证据。
func (a *registeredExecution) checkDetailRefs42(t *testing.T, detail object) {
	t.Helper()
	require.Len(t, detail["facts"], 3)
	for _, raw := range detail["facts"].([]any) {
		fact := raw.(map[string]any)
		ref := fmt.Sprint(fact["reference"])
		require.True(t, strings.HasPrefix(ref, "arr:"))
		require.NotContains(t, ref, "门店登记簿")
		require.NotContains(t, ref, "门店电话记录")
	}
}
