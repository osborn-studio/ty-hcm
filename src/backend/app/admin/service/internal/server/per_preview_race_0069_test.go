// 两人同时处理一张单时，晚到的人只是在看预览，也要说清状态已变化，不能报成服务不可用。
package server_test

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0069PreviewRace 一方的确认先排队，另一方的预览后排队。确认成功后，预览按最新状态回答。
func TestPER0069PreviewRace(t *testing.T) {
	t.Run("同意先成", func(t *testing.T) {
		a := approvalSetup(t)
		out := a.submitApproval(t)
		approve, withdraw := approvalAction(out, "APPROVE"), approvalAction(out, "WITHDRAW")
		calls := [2]act69{change69(t, a.checker, approve), post69(t, a.reader, approvalPath+"preview", withdraw)}
		// 同意的第一笔事务只作准备，第二笔才是办理。
		require.Equal(t, [2]int{200, 409}, order69{precheck: true}.run(t, a.fixture, calls))
	})
	t.Run("共用待办", func(t *testing.T) {
		pair, _, q := poolRaceSetup0015(t)
		late := maps.Clone(q[1])
		delete(late, "proof")
		delete(late, "requestId")
		calls := [2]act69{post69(t, pair.reader, approvalPath+"change", q[0]), post69(t, pair.checker, approvalPath+"preview", late)}
		require.Equal(t, [2]int{200, 409}, order69{precheck: true}.run(t, pair.fixture, calls))
	})
	// 共用待办要等有人接单才写上审批人，发起人排在后面的预览会发现办理依据已变，须从头再取一次。
	t.Run("发起人撤回", func(t *testing.T) {
		a, sent, q := poolWaiting69(t)
		calls := [2]act69{post69(t, a.agent, approvalPath+"change", q), post69(t, a.reader, approvalPath+"preview", approvalAction(sent, "WITHDRAW"))}
		require.Equal(t, [2]int{200, 409}, order69{precheck: true}.run(t, a.fixture, calls))
	})
	t.Run("撤回先成", func(t *testing.T) {
		a := approvalSetup(t)
		out := a.submitApproval(t)
		approve, withdraw := approvalAction(out, "APPROVE"), approvalAction(out, "WITHDRAW")
		calls := [2]act69{change69(t, a.reader, withdraw), post69(t, a.checker, approvalPath+"preview", approve)}
		require.Equal(t, [2]int{200, 409}, ordered69(t, a.fixture, false, calls))
	})
}

// poolSent69 共用待办的发起人、一位候选审批人和已送审的单。
type poolSent69 struct {
	*approvalEnv
	agent *fixture // 先接单的审批人
}

// poolWaiting69 两位审批人共用一张待办，返回送审结果和其中一位已备好的同意请求。
func poolWaiting69(t *testing.T) (*poolSent69, object, object) {
	t.Helper()
	a := termsSetup(t)
	agent := a.approvalAgent(t, "term_approve")
	role := role0015(t, a.approvalEnv)
	a.call(t, termPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "ROLE", "roleId": role}), 200)
	draft, _ := termDocket0015(t, a)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	return &poolSent69{approvalEnv: a.approvalEnv, agent: agent}, out, poolPending0015(t, agent, out)
}
