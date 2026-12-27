// P49、P76 对实际送审和待执行单，工作台不能沿用旧协议的指令名。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"slices"
	"testing"
)

// TestPER0063ReturnedDesk 独立退回后的新修订仍归原经办，可以修改安排，但不是新的审批任务。
func TestPER0063ReturnedDesk(t *testing.T) {
	o, draft := preparedDesk63(t)
	sent := approvalConfirm(t, o.reader, approvalAction(draft, "SUBMIT"))
	o.view(t, o.checker, sent)
	q := approvalAction(sent, "RETURN")
	q["reason"] = "安排需重新核实"
	result := approvalConfirm(t, o.checker, q)
	if result["revisionNo"] != "2" {
		t.Fatal("退回没有产生新修订")
	}
	p := liveProgress63(t, o.reader, o.d.CaseID)
	if p.Label != "审批退回" || !slices.Contains(p.Actions, "EDIT_JOB") || slices.Contains(p.Actions, "APPROVE") || slices.Contains(p.Actions, "REVISE") {
		t.Fatal("原经办不能更正退回单", p)
	}
}

// TestPER0063ArrivalDesk 原执行员可在实际批准单办理未到，不能因取消权限混入其他动作。
func TestPER0063ArrivalDesk(t *testing.T) {
	a, draft, spec := entry0037(t, true)
	officer := a.approvalAgent(t, "execute", "terminate")
	spec["arrivalState"] = "CANCELLED"
	ap := a.approve0031(t, draft, spec)
	reasonVault0016(t, officer)
	q := pendingAction(t, officer, cancel0017(ap, "NO_SHOW"))
	id := a.db.Client.HcmPerDocket.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).CaseID
	p := liveProgress63(t, officer, id)
	if p.Tab != "待到岗" || !slices.Contains(p.Actions, "NO_SHOW") || !slices.Contains(p.Actions, "ARRIVED") || slices.Contains(p.Actions, "CANCEL") {
		t.Fatal("待到岗动作错误", p)
	}
	// 办理仍走独立预览、确认，与工作台查询共用原单及已核准指令。
	officer.call(t, approvalPath+"change", q, 200)
}
