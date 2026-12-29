// 实际到岗日受阻后按最新期间状态复核，经办详情和正式预览口径一致。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestPERPage0005RestoreEntry 原批准已报到并查验，撤锁后独立处理人可恢复原单。
func TestPERPage0005RestoreEntry(t *testing.T) {
	x, a := approved0043(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	agent := reviewAgent28(t, x, "m5", "recover", "exception_return", "execute", "terminate", "entry")
	report := a.report42(t, day, "94")
	a.inspect42(t, report["arrivalId"].(string), 200)
	lock := arrivalLock44(t, x, a, day)
	blocked := approvalConfirm(t, a.reader, entryAction(a.ready, "BLOCK"))
	require.Equal(t, "PER_PERIOD_LOCK", blocked["issue"])
	checkEntryLocked(t, agent, blocked)
	// 解除原锁后对同一不可变版本重新核实，不依赖再次入队。
	x.db.Client.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(x.ctx)
	after := blockedDetail5(t, agent, blocked)
	require.Equal(t, []any{"RESTORE"}, after["actions"])
	agent.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 200)
	limited := reviewAgent28(t, x, "m6", "terminate")
	require.NotContains(t, blockedDetail5(t, limited, blocked)["actions"], "RESTORE")
	limited.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 403)
	a.recheckRestored(t, agent, blocked, report)
	x.repeatEntryLock(t, a, agent)
}

// checkEntryLocked 锁有效时列表仍保留受阻原因，详情和正式预览都不准恢复。
func checkEntryLocked(t *testing.T, agent *fixture, blocked object) {
	page := agent.call(t, approvalPath+"desk", object{"tab": "blocked"}, 200)
	item := page["items"].([]any)[0].(object)
	require.Equal(t, "ARRIVAL_LOCK", item["blockedKind"])
	require.Contains(t, item["blockedReason"], "实际到岗日所在期间已锁定")
	agent.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 409)
	before := blockedDetail5(t, agent, blocked)
	require.NotContains(t, before["actions"], "RESTORE")
}

// recheckRestored 恢复只回到待查验，旧亲验不能直接派发，重新查验仍可继续办理。
func (a *registeredExecution) recheckRestored(t *testing.T, agent *fixture, blocked, report object) {
	ready := approvalConfirm(t, agent, entryAction(blocked, "RESTORE"))
	require.Equal(t, "READY", ready["execution"])
	a.reader.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	a.inspect42(t, report["arrivalId"].(string), 200)
	a.reader.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 200)
	a.ready = ready
}

// repeatEntryLock 再次遇锁后不能借第一次恢复的失效凭据跳过新一轮查验。
func (x *formal0037) repeatEntryLock(t *testing.T, a *registeredExecution, agent *fixture) {
	lock := arrivalLock44(t, x, a, a.before.BusinessDate.Format(time.DateOnly))
	blocked := approvalConfirm(t, a.reader, entryAction(a.ready, "BLOCK"))
	x.db.Client.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(x.ctx)
	ready := approvalConfirm(t, agent, entryAction(blocked, "RESTORE"))
	a.reader.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
}
