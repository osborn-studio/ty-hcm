// 确认到岗已受理、正式办理中断时，页面只能显示待核，后端要留下能找到原单的安全记录。
package server_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/pkg/entgo/viewer"
)

// deliveryRows 取出带单据编号的记录，其余首行和结果行不属于本次投递。
func deliveryRows(t *testing.T, raw string) []object {
	t.Helper()
	var rows []object
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		var row object
		require.NoError(t, json.Unmarshal([]byte(line), &row))
		if row["case"] != nil {
			rows = append(rows, row)
		}
	}
	return rows
}

// TestPER0016DeliveryLog 中断只记一条，含类别、原单编号和追踪号，不含姓名、证件和故障原文。
func TestPER0016DeliveryLog(t *testing.T) {
	a := arrivalOwner16(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.inspectOther16(t)
	failed := failOnboardAudit(a.approvalEnv)
	q := pendingAction(t, a.officer, entryAction(a.ready, "DISPATCH"))
	buf := captureLog(t)
	got := a.officer.call(t, approvalPath+"change", q, 200)
	// 受理已提交，办理整体回滚，只能待核。
	require.True(t, failed.Load())
	require.Equal(t, "CHECKING", got["execution"])
	a.checkDelivery16(t, buf.String(), q["requestId"].(string))
	a.checkLost16(t, q, got["executionVersion"])
}

// checkDelivery16 受理记录与中断记录用同一个追踪号，可查到办理人和时间。
func (a *takeoverSample) checkDelivery16(t *testing.T, raw, request string) {
	t.Helper()
	rows := deliveryRows(t, raw)
	require.Len(t, rows, 1)
	require.Equal(t, "error", rows[0]["level"])
	require.Equal(t, "FAILED", rows[0]["result"])
	require.EqualValues(t, a.before.CaseID, rows[0]["case"])
	require.NotEmpty(t, rows[0]["stack"])
	c := a.db.Client.HcmCommand.Query().Where(hcmcommand.RequestKey(request)).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	require.Equal(t, c.TraceID, rows[0]["traceId"])
	// 字段固定，不带任何自由文本。
	require.ElementsMatch(t, []string{"time", "level", "traceId", "action", "result", "reason", "case", "stack"}, slices.Collect(maps.Keys(rows[0])))
	require.NotContains(t, raw, "模拟入职变更审计失败")
}

// checkLost16 页面按原单核实一次就能走出待核：没有办成转受阻，不会再派发一次。
func (a *takeoverSample) checkLost16(t *testing.T, sent object, edition any) {
	t.Helper()
	request := sent["requestId"]
	read := object{"caseId": fmt.Sprint(a.before.CaseID), "requestId": request, "resultOnly": true}
	require.Equal(t, "CHECKING", a.officer.call(t, arrivalPath42+"detail", read, 200)["executionState"])
	// 页面只换动作和回执里的执行版本，其余沿用到岗那次的内容。
	check := maps.Clone(sent)
	check["action"], check["executionVersion"] = "CHECK", edition
	delete(check, "requestId")
	delete(check, "proof")
	approvalConfirm(t, a.officer, check)
	// 仍用到岗的请求号回读，尝试次数没有增加。
	require.Equal(t, "BLOCKED", a.officer.call(t, arrivalPath42+"detail", read, 200)["executionState"])
	e := a.db.Client.HcmExecution.Query().Where(hcmexecution.RevisionID(a.before.ID)).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	require.EqualValues(t, 1, e.AttemptNo)
}
