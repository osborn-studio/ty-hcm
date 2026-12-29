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
