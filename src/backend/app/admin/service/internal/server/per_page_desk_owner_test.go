// 等接收店确认时，经办在「我发起的」里仍看得到自己这张单的门店、内容和进度，接收人看不到员工原来的门店。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPERPage0003DeskReceiveOwner 同一张待接收的单，经办和接收人各看各的。
func TestPERPage0003DeskReceiveOwner(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{Name: "合成接收员工"})
	a.receivePolicies45(t)
	a.assignment7(t, true)
	a.advance7(t, 1)
	q := a.action7(1)
	q["kind"], q["targetObjectId"], q["positionKey"], q["departmentId"], q["payGroup"] = "SECONDMENT", "b", "post2", "4002", "pay2"
	q["parentSegment"], q["lastDay"] = a.segment7("PRIMARY").SegmentNo, a.date7(2)
	sent := a.send7(t, postChange45, q)
	own := deskLine3(t, a.reader, "mine", sent)
	for _, key := range []string{"storeName", "effectiveOn", "content", "progress", "waiting"} {
		require.NotEmpty(t, own[key], key)
	}
	// 「确认接收」是接收人要做的事，不能写成经办的。
	require.Empty(t, own["requiredAction"])
	// 接收人要确认的是姓名、工号、日期和岗位，员工原来的门店不给。
	row := deskLine3(t, a.checker, "pending", sent)
	require.Equal(t, "确认接收", row["requiredAction"])
	require.Equal(t, "接收岗位", row["positionName"])
	require.Empty(t, row["storeName"])
}

// deskLine3 某人工作台某一栏里的这张单。
func deskLine3(t *testing.T, who *fixture, tab string, sent object) object {
	t.Helper()
	page := who.call(t, approvalPath+"desk", object{"tab": tab}, 200)
	for _, item := range page["items"].([]any) {
		if row := item.(object); row["caseId"] == sent["caseId"] {
			return row
		}
	}
	t.Fatal("工作台里没有这张单：" + tab)
	return nil
}
