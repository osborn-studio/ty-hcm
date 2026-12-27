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

// TestPER0018RoleReplay 旧角色增员不影响原指派回查，原人失权后也不能借用新成员的资格。
func TestPER0018RoleReplay(t *testing.T) {
	a := approvalSetup(t)
	other := a.approvalAgent(t, "return")
	id := publishUserID(t, other)
	role := role0015(t, a)
	draft := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "ROLE", "roleId": role}), 200)
	// 受理时仅原审批人有完整的节点授权。
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	q := approvalAction(sent, "APPROVE")
	out := approvalConfirm(t, a.checker, q)
	// 第二位成员在决定完成后取得审批权，切换后仍按原任务和原命令验权。
	perDirect(t, a.fixture, float64(id), "approve")
	cutover18(t, a)
	a.checkLostNode18(t, a.checker, q, out)
}

// TestPER0018ReboundDecision 同一账号和自然人换绑后补授审批权，也不能取回旧绑定的决定。
func TestPER0018ReboundDecision(t *testing.T) {
	a := approvalSetup(t)
	q := approvalAction(a.submitApproval(t), "APPROVE")
	approvalConfirm(t, a.checker, q)
	cutover18(t, a)
	a.checker.call(t, approvalPath+"change", q, 200)
	// 沿用隔离库换绑事务，仅替换实办人的绑定段。
	m := *a.matchEnv
	m.reader = a.checker
	rebindExportReader(t, &approvalEnv{matchEnv: &m})
	a.checker.call(t, approvalPath+"change", q, 401)
	perDirect(t, a.fixture, a.account, "approve")
	current := perLoginHTTP(t, a.fixture, a.checker.login)
	current.call(t, approvalPath+"change", q, 403)
}
