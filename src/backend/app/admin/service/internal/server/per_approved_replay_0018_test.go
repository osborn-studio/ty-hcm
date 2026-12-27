// 切换前已提交的旧审批只允许原请求回读，切换后不得续写。
package server_test

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0018ApprovedReplay 旧单已获批时原审批人能取回原结果，改载荷或失权不行。
func TestPER0018ApprovedReplay(t *testing.T) {
	a := approvalSetup(t)
	pending := a.submitApproval(t)
	q := approvalAction(pending, "APPROVE")
	out := approvalConfirm(t, a.checker, q)
	cutover18(t, a)
	before := legacyCounts18(t, a.fixture)
	got := a.checker.call(t, approvalPath+"change", q, 200)
	if out["state"] != "APPROVED" || out["execution"] != "READY" || !reflect.DeepEqual(out, got) {
		t.Fatal("旧审批没有返回原决定和执行")
	}
	// 原键不能借切换改变已提交的内容。
	bad := maps.Clone(q)
	bad["expectedVersion"] = "99"
	a.checker.call(t, approvalPath+"change", bad, 409)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) || a.db.Client.HcmExecution.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("切换后回查写入了新受理或执行")
	}
	a.revokeApproval(t)
	a.checker.call(t, approvalPath+"change", q, 403)
}

// TestPER0018DelegatedReplay 同一人同代两份旧委托按原件各自核权，撤一份不影响另一份。
func TestPER0018DelegatedReplay(t *testing.T) {
	a := transferSetup(t, true)
	s := &legacySteps15{transferEnv: a, operator: a.approvalAgent(t, "approve")}
	first, last := s.assign(t)
	s.complete(t)
	cutover18(t, a.approvalEnv)
	s.operator = perLoginHTTP(t, a.fixture, s.operator.login)
	s.checkReplay(t)
	// 切换后仍核实调用人的原委托和最小可见范围。
	expireWorkDelegation(t, first, false)
	s.operator.call(t, approvalPath+"change", s.receive, 403)
	s.checkFinal(t)
	expireWorkDelegation(t, last, true)
	s.operator.call(t, approvalPath+"change", s.approve, 403)
}

// TestPER0018ReturnedReplay 切换前原送审和退回已各自提交，两笔均只返回原单的最新获权状态。
func TestPER0018ReturnedReplay(t *testing.T) {
	a := approvalSetup(t)
	draft := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	q := approvalAction(draft, "SUBMIT")
	out := approvalConfirm(t, a.reader, q)
	back := approvalAction(out, "RETURN")
	back["reason"] = "调整到岗日"
	returned := approvalConfirm(t, a.checker, back)
	cutover18(t, a)
	before := legacyCounts18(t, a.fixture)
	// 退回后保留原单，旧指派没有自动开稿。
	got := a.checker.call(t, approvalPath+"change", back, 200)
	sent := a.reader.call(t, approvalPath+"change", q, 200)
	if !reflect.DeepEqual(returned, got) || sent["state"] != "RETURNED" || sent["acceptNo"] != out["acceptNo"] ||
		!slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("旧单审批回查串号或产生新写")
	}
}
