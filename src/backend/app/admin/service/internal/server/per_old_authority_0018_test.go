// 旧指派已办决定的回查仍受原节点及原委托双方权限约束。
package server_test

import (
	"reflect"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0018PrincipalLost 只收回原应办人的审批权，委托和代理人资格保持不变。
func TestPER0018PrincipalLost(t *testing.T) {
	a := approvalSetup(t)
	agent := a.approvalAgent(t, "approve")
	a.approveDelegate(t, "a")
	q := approvalAction(a.submitApproval(t), "APPROVE")
	out := approvalConfirm(t, agent, q)
	cutover18(t, a)
	agent = perLoginHTTP(t, a.fixture, agent.login)
	a.checkLostNode18(t, agent, q, out)
}

// TestPER0018ReturnLost 收回审批资格后，仅剩退回许可不能回查原决定。
func TestPER0018ReturnLost(t *testing.T) {
	a := approvalSetup(t)
	q := approvalAction(a.submitApproval(t), "RETURN")
	q["reason"] = "请更正到岗日"
	out := approvalConfirm(t, a.checker, q)
	cutover18(t, a)
	a.checkLostNode18(t, a.checker, q, out)
}

// checkLostNode18 核实切换后原绑定仍可查，收权后读回被拒且没有新受理。
func (a *approvalEnv) checkLostNode18(t *testing.T, reader *fixture, q, original object) {
	t.Helper()
	before := legacyCounts18(t, a.fixture)
	if got := reader.call(t, approvalPath+"change", q, 200); !reflect.DeepEqual(got, original) || !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("回查没有返回原决定")
	}
	a.revokeApproval(t)
	before = legacyCounts18(t, a.fixture)
	reader.call(t, approvalPath+"change", q, 403)
	// 只允许独立拒绝审计，不得重复受理或改变任务。
	before[1]++
	e := a.db.Client.HcmEvent.Query().Where(hcmevent.EventCode("WF_DENIED"), hcmevent.Outcome("DENIED")).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if e.CommandID != nil || string(e.Details) != "{}" || !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("失权回查改变了原办理记录")
	}
}
