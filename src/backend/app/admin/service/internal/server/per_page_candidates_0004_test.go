// 图 30 的合格名单只能由当前处置人读取，查阅本身不改变指派。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// candidatePath4 对应生成的换审批人只读入口。
const candidatePath4 = approvalPath + "candidates"

// TestPERPage0004Candidates 原件授权撤销、恢复及换代后的名单分别重算。
func TestPERPage0004Candidates(t *testing.T) {
	a := approvalAt(t, originalCatalog0015, "4001")
	agent := a.approvalAgent(t, "recover", "exception_return")
	sent, _ := submitEntry0015(t, a)
	// 原代仍有审批人时不属于处置范围。
	agent.call(t, candidatePath4, candidateQuery4(sent), 403)
	originalUse0015(t, false)
	blocked := approvalConfirm(t, agent, approvalAction(sent, "SUSPEND"))
	q := candidateQuery4(blocked)
	require.Equal(t, "0", agent.call(t, candidatePath4, q, 200)["total"])
	// 新人合格时经办和审批人均不能读取处置名单。
	originalUse0015(t, true)
	a.reader.call(t, candidatePath4, q, 403)
	a.checker.call(t, candidatePath4, q, 403)
	assertCandidates4(t, agent, q)
	// 查阅不受理操作，仍可用原单版本和原因重新派发。
	change := approvalAction(blocked, "REASSIGN")
	change["reason"] = "已恢复查验资格"
	approvalConfirm(t, agent, change)
	agent.call(t, candidatePath4, q, 403)
}

// candidateQuery4 与原审批动作使用一致的工作台定位。
func candidateQuery4(sent object) object {
	q := compareQuery(sent)
	q["generation"], q["page"], q["pageSize"] = sent["generation"], 1, 20
	return q
}

// assertCandidates4 保留姓名、负责范围及资格，不返回内部授权号或人员标识。
func assertCandidates4(t *testing.T, agent *fixture, q object) {
	t.Helper()
	page := agent.call(t, candidatePath4, q, 200)
	require.Equal(t, "1", page["total"])
	row := page["items"].([]any)[0].(object)
	require.Len(t, row, 3)
	require.NotEmpty(t, row["name"])
	require.NotEmpty(t, row["scopes"])
	require.Equal(t, true, row["canApprove"])
	// 页码超出结果只给授权总数，旧代次和过大页长拒绝。
	q["page"], q["snapshot"] = 2, page["snapshot"]
	next := agent.call(t, candidatePath4, q, 200)
	require.Empty(t, next["items"])
	require.Equal(t, "1", next["total"])
	q["pageSize"] = 101
	agent.call(t, candidatePath4, q, 400)
	q["pageSize"], q["generation"] = 20, 999
	agent.call(t, candidatePath4, q, 409)
}
