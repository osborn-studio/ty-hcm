// P49、P73 从正式发单到真实生效，均按首次取得的同一原单号查询。
package server_test

import (
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0063FormalDesk 本人提交前和核验完成前不得送审，终审人不能越过任务直接入职。
func TestPER0063FormalDesk(t *testing.T) {
	x := startFormal0037(t)
	d := x.register0037(t)
	id := d.CaseID
	p := liveProgress63(t, x.reader, id)
	if p.Tab != "等员工" || p.Waiting != "员工本人" || slices.Contains(p.Actions, "SUBMIT") {
		t.Error("发单后未等本人填写", p)
	}
	v := x.fill0037(t, d)
	v.checkVerify63(t)
	sent := repeatedSubmit63(t, x.approvalEnv, v.draft)
	// 审批权限取本代实际任务，不能用经办或执行人身份替代。
	p = liveProgress63(t, x.checker, id)
	if p.Tab != "审批中" || !slices.Equal(p.Actions, []string{"APPROVE", "RETURN"}) {
		t.Error("独立审批任务不符", p)
	}
	v.view(t, x.checker, sent)
	ap := approvalConfirm(t, x.checker, approvalAction(sent, "APPROVE"))
	x.checkArrived63(t, v, ap)
}

// checkVerify63 分别核对本人提交后和七项原件核验后的同一单。
func (v *intake0035) checkVerify63(t *testing.T) {
	t.Helper()
	p := liveProgress63(t, v.reader, v.d.CaseID)
	if p.Tab != "等 HR 核验" || p.Waiting != "经办 HR" || slices.Contains(p.Actions, "SUBMIT") {
		t.Error("未核验即可送审或错误阶段", p)
	}
	v.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
	for _, f := range []per.PhotoField{per.IDType, per.IDName, per.IDNumber, per.IDExpiry, per.CardNumber, per.CardBank, per.CardHolder} {
		v.verifyField0037(t, f)
	}
	// 预览和工作台必须基于同一次核实，允许下一步且不授予终审或到岗。
	p = liveProgress63(t, v.reader, v.d.CaseID)
	if !slices.Contains(p.Actions, "SUBMIT") || slices.Contains(p.Actions, "APPROVE") || slices.Contains(p.Actions, "ARRIVED") {
		t.Error("核验后操作有误", p)
	}
}

// checkArrived63 批准须等到岗，只有真实报到、亲验和执行后才返回已入职。
func (x *formal0037) checkArrived63(t *testing.T, v *intake0035, ap object) {
	t.Helper()
	id := v.d.CaseID
	p := liveProgress63(t, x.reader, id)
	if p.Tab != "待到岗" || p.Waiting != "到岗确认人" || slices.Contains(p.Actions, "WITHDRAW") {
		t.Error("终审后阶段错误", p)
	}
	x.arrive0037(t, v, ap)
	p = liveProgress63(t, x.reader, id)
	if p.Label != "已入职" || p.Waiting != "没有" || slices.Contains(p.Actions, "ARRIVED") || slices.Contains(p.Actions, "NO_SHOW") {
		t.Error("入职完成仍可重复办理", p)
	}
}
