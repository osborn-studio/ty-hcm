// P49、P76 对实际送审和待执行单，工作台不能沿用旧协议的指令名。
package server_test

import (
	"fmt"
	"go-wind-admin/pkg/entgo/viewer"
	"slices"
	"testing"
)

// returnableDesk63 退回必须有完整用工安排和可按原修订回查的材料。
func returnableDesk63(t *testing.T) *intake0035 {
	t.Helper()
	x := startFormal0037(t)
	d := x.register0037(t)
	if slices.Contains(liveProgress63(t, x.reader, d.CaseID).Actions, "SUBMIT") {
		t.Fatal("缺件仍有送审操作")
	}
	r := x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)
	draft := object{"caseId": fmt.Sprint(d.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "version": fmt.Sprint(r.Version)}
	x.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	// 换稿要沿用本修订的用工安排和原件用途，走本人填写、核验后再退回。
	o := x.fill0037(t, d)
	o.checkVerify63(t)
	return o
}

// TestPER0063ReturnedDesk 独立退回后的新修订仍归原经办，可以修改安排，但不是新的审批任务。
func TestPER0063ReturnedDesk(t *testing.T) {
	o := returnableDesk63(t)
	sent := approvalConfirm(t, o.reader, approvalAction(o.draft, "SUBMIT"))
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
