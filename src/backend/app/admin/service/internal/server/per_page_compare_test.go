// 审批详情通过正式登录、送审和独立接收步骤验证字段边界。
package server_test

import "testing"

// comparePath 走生成的审批详情路由。
const comparePath = approvalPath + "compare"

// compareQuery 用工作台原单及当前修订版本回读。
func compareQuery(sent object) object {
	return object{"caseId": sent["caseId"], "revisionNo": sent["revisionNo"], "expectedVersion": sent["version"]}
}

// TestPERPage0003CompareReceive 同一个人兼任接收和终审时，第一步只能查看四项。
func TestPERPage0003CompareReceive(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{Name: "合成接收员工"})
	a.receivePolicies45(t)
	a.assignment7(t, true)
	a.advance7(t, 1)
	q := a.action7(1)
	q["kind"], q["targetObjectId"], q["positionKey"], q["departmentId"], q["payGroup"] = "SECONDMENT", "b", "post2", "4002", "pay2"
	q["parentSegment"], q["lastDay"] = a.segment7("PRIMARY").SegmentNo, a.date7(2)
	sent := a.send7(t, postChange45, q)
	// 经办人和执行人均不是本步接收人。
	a.reader.call(t, comparePath, compareQuery(sent), 403)
	a.officer.call(t, comparePath, compareQuery(sent), 403)
	row := a.checker.call(t, comparePath, compareQuery(sent), 200)
	if len(row) != 4 || row["name"] != "合成接收员工" || row["position"] != "接收岗位" || row["date"] != a.date7(1) || row["staffNo"] == nil || row["staffNo"] == "" {
		t.Fatal("接收人应只收到姓名、工号、日期、岗位")
	}
}

// TestPERPage0003ComparePart 兼岗的预占、岗位、人员、理由及提交事件来自真实工作。
func TestPERPage0003ComparePart(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{Name: "合成兼岗员工"})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	sent := a.part7(t, true)
	stale := compareQuery(sent)
	stale["expectedVersion"] = "987"
	a.checker.call(t, comparePath, stale, 409)
	row := a.checker.call(t, comparePath, compareQuery(sent), 200)
	detail := row["comparison"].(object)
	if row["name"] != "合成兼岗员工" || detail["reason"] != "根据实际工作安排办理" || detail["before"].(object)["position"] == detail["after"].(object)["position"] {
		t.Fatal("变动前后安排或理由不全")
	}
	// 核对送审形成的真实预占，不能把本单重复扣减。
	post := detail["posts"].([]any)[0].(object)
	if post["change"] != "ADD" || post["position"] != "补充岗位" || post["first"] != a.date7(1) || post["shortage"] != float64(0) || post["held"] != float64(1) || post["capacity"] != float64(1) {
		t.Fatal("兼岗日期或编制不符")
	}
	if detail["records"].([]any)[0].(object)["action"] != "SUBMIT" {
		t.Fatal("遗漏送审记录")
	}
}
