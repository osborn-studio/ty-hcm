// 用正式员工和原离职单验证变动前后及查阅不推进审批。
package server_test

import (
	"testing"
	"time"
)

// TestPERPage0003CompareExit 原离职与待改期都要保留原因和交接。
func TestPERPage0003CompareExit(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	sent := a.sent52(t)
	detail := a.checker.call(t, comparePath, compareQuery(sent), 200)["comparison"].(object)
	last := a.last.Format(time.DateOnly)
	if detail["reason"] != "CONTRACT_END" || detail["explanation"] != "合成到期说明" || detail["after"].(object)["lastDay"] != last || len(detail["handovers"].([]any)) != 7 {
		t.Fatal("离职原因、截止或交接缺失")
	}
	if detail["posts"].([]any)[0].(object)["change"] != "RELEASE" {
		t.Fatal("离职未列原主岗释放")
	}
	// 批准后申请改期，未批准的改期不能覆盖原截止。
	a.approved52(t, sent)
	q := entryAction(a.ready, "RESCHEDULE_EXIT")
	next := a.last.AddDate(0, 0, 1).Format(time.DateOnly)
	q["exitChange"], q["reason"] = object{"lastDay": next}, "调整最后工作日"
	changed := approvalConfirm(t, a.reader, q)
	d := a.checker.call(t, comparePath, compareQuery(changed), 200)["comparison"].(object)
	if d["originalCaseId"] != sent["caseId"] || d["before"].(object)["lastDay"] != last || d["after"].(object)["lastDay"] != next || d["reason"] != "调整最后工作日" || len(d["handovers"].([]any)) != 7 {
		t.Fatal("改期对照有误")
	}
}

// TestPERPage0003CompareCancel 取消申请应明确继续在职且不虚构新末日。
func TestPERPage0003CompareCancel(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	a.issue52(t)
	q := entryAction(a.ready, "CANCEL_EXIT")
	q["reason"] = "继续在岗"
	sent := approvalConfirm(t, a.reader, q)
	d := a.checker.call(t, comparePath, compareQuery(sent), 200)["comparison"].(object)
	if d["kind"] != "CANCEL_EXIT" || d["after"].(object)["lastDay"] != nil || d["before"].(object)["lastDay"] != a.last.Format(time.DateOnly) || d["posts"].([]any)[0].(object)["change"] != "KEEP" {
		t.Fatal("取消仍显示拟离职或释放编制")
	}
}

// TestPERPage0003CompareRestore 更正延后只补主岗并标出拟恢复，不提前恢复雇佣。
func TestPERPage0003CompareRestore(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	agent := a.approvalAgent(t, "exit_execute")
	a.officer53(t, agent)
	a.last = a.job.ValidFrom
	a.issue52(t)
	// 确认后发起更正，原雇佣保持截止。
	done := a.confirm51(t)
	next := a.last.AddDate(0, 0, 4).Format(time.DateOnly)
	sent := approvalConfirm(t, agent, correction53(done, next))
	d := a.checker.call(t, comparePath, compareQuery(sent), 200)["comparison"].(object)
	if d["restore"] != true || d["after"].(object)["lastDay"] != next || d["posts"].([]any)[0].(object)["change"] != "ADD" {
		t.Fatal("更正恢复内容错误")
	}
	if a.db.Client.HcmPerEmployment.GetX(a.ctx, a.job.ID).ExitRef == nil {
		t.Fatal("审批详情提前改变工作状态")
	}
}
