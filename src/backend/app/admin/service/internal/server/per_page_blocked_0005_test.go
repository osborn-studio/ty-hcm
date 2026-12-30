// 通过生成的管理端路由核验独立处置、回避和原号查询。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

// TestPERPage0005Blocked 空名单入口由当前授权决定，审批人员恢复后重算动作。
func TestPERPage0005Blocked(t *testing.T) {
	a := approvalAt(t, originalCatalog0015, "4001")
	agent := a.approvalAgent(t, "recover", "exception_return")
	sent, _ := submitEntry0015(t, a)
	query := object{"tab": "blocked", "page": 1, "pageSize": 20}
	const path = approvalPath + "desk"
	empty := agent.call(t, path, query, 200)
	require.Equal(t, true, empty["canResolveBlocked"])
	require.Empty(t, empty["items"])
	require.NotContains(t, a.reader.call(t, path, query, 200), "canResolveBlocked")
	// 撤销必须的原件资格，原池无合格人。
	originalUse0015(t, false)
	q := approvalAction(sent, "SUSPEND")
	blocked := approvalConfirm(t, agent, q)
	assertBlocked5(t, agent, blocked)
	assertResult5(t, agent, a.reader, q)
	// 原池已挂起，合格人恢复后只能按现行名单换人。
	originalUse0015(t, true)
	require.Equal(t, []any{"REASSIGN"}, blockedDetail5(t, agent, blocked)["actions"])
}

// assertBlocked5 经办者可看原因但不能看到处置详情。
func assertBlocked5(t *testing.T, agent *fixture, blocked object) {
	query := object{"tab": "blocked", "page": 1, "pageSize": 20}
	page := agent.call(t, approvalPath+"desk", query, 200)
	require.Equal(t, "1", page["total"])
	row := page["items"].([]any)[0].(object)
	require.Equal(t, "APPROVAL_EMPTY", row["blockedKind"])
	require.Equal(t, "ENTRY", row["documentKind"])
	require.Equal(t, "当前没有可处理的审批人", row["blockedReason"])
	require.Contains(t, row["nextStep"], "审批退回")
	detail := blockedDetail5(t, agent, blocked)
	require.Equal(t, []any{"EXCEPTION_RETURN"}, detail["actions"])
	require.Equal(t, "ENTRY", detail["kind"])
	require.NotEmpty(t, detail["after"].(object)["date"])
	require.Equal(t, "SUBMIT", detail["records"].([]any)[0].(object)["action"])
	require.NotContains(t, detail, "proof")
}

// blockedDetail5 原修订和版本缺一不可。
func blockedDetail5(t *testing.T, agent *fixture, v object) object {
	q := compareQuery(v)
	q["blocked"] = true
	return agent.call(t, comparePath, q, 200)["comparison"].(object)
}

// assertResult5 只允许持有原授权的本人回查，不可借请求号跨人查阅。
func assertResult5(t *testing.T, agent, other *fixture, q object) {
	query := object{"requestId": q["requestId"], "action": "SUSPEND", "caseId": q["caseId"], "resultOnly": true}
	receipt := agent.call(t, approvalPath+"preview", query, 200)
	require.Equal(t, "SUSPEND", receipt["resultAction"])
	require.Equal(t, "BLOCKED", receipt["state"])
	require.Nil(t, receipt["data"])
	other.call(t, approvalPath+"preview", query, 403)
	query["requestId"] = "synthetic-missing"
	agent.call(t, approvalPath+"preview", query, 404)
	query = object{"blocked": true, "revisionNo": q["revisionNo"], "caseId": q["caseId"], "expectedVersion": q["expectedVersion"]}
	other.call(t, comparePath, query, 403)
	agent.call(t, comparePath, query, 409)
}

// TestPERPage0005MoveLock 解锁前后必须重新核实，禁止仅凭终止权限关闭。
func TestPERPage0005MoveLock(t *testing.T) {
	a, segment := lockedEnd58(t)
	sent := a.send7(t, postEnd45, a.end45(segment, a.date7(2)))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	lock := a.lockEnd45(t, fmt.Sprint(sent["caseId"]), a.date7(3))
	blocked := a.blockLockedEnd45(t, ready)
	query := object{"tab": "blocked", "page": 1, "pageSize": 20}
	page := a.officer.call(t, approvalPath+"desk", query, 200)
	row := page["items"].([]any)[0].(object)
	require.Equal(t, "MOVE_LOCK", row["blockedKind"])
	require.Contains(t, row["nextStep"], "原工作")
	require.Equal(t, []any{"TERMINATE"}, blockedDetail5(t, a.officer, blocked)["actions"])
	// 锁被撤销时只许恢复原批准。
	a.db.Client.HcmPerPeriodLock.UpdateOne(lock).SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(a.ctx)
	require.Equal(t, []any{"RESTORE"}, blockedDetail5(t, a.officer, blocked)["actions"])
}

// TestPERPage0005NumberWait 补录撞号后，原审批即使有人也只能等待核号，不准终止。
func TestPERPage0005NumberWait(t *testing.T) {
	x := startFormal0037(t)
	v := x.fillFormal0037(t, formalApplicant0037{})
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, x.checker, sent)
	agent := reviewAgent28(t, x, "m5", "recover", "exception_return")
	q := object{"tab": "blocked"}
	require.Empty(t, agent.call(t, approvalPath+"desk", q, 200)["items"])
	x.freezeNumber0037(t, "co1")
	// 对照真实号段和预留状态，不借其他公司的发号冲突。
	page := agent.call(t, approvalPath+"desk", q, 200)
	require.Equal(t, "1", page["total"])
	row := page["items"].([]any)[0].(object)
	require.Equal(t, "NUMBER_PENDING", row["blockedKind"])
	require.Equal(t, []any{"VIEW_BLOCKED"}, row["actions"])
	require.Empty(t, blockedDetail5(t, agent, sent)["actions"])
}

// lockedEnd58 在隔离时钟推进前授权，业务日期仍推进到兼岗次日。
func lockedEnd58(t *testing.T) (*formalMove7, string) {
	t.Helper()
	a := beginMove7(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.grantEnd45(t)
	a.advance7(t, 1)
	_, segment := a.partEnd45(t)
	a.advance7(t, 2)
	return a, segment
}
