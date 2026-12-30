// 异动取消的申请人和复核人不能混用原单，办理结果绑定原受理人。
package server_test

import (
	"crypto/rand"
	"fmt"
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPERPage0005MoveResult 只读受理结果，不重新执行，不允许查询他人的请求。
func TestPERPage0005MoveResult(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.term7(t, "relation_change")
	a.advance7(t, 1)
	in := a.action7(1)
	in["relation"], in["occupy"] = "LABOR", true
	draft := a.reader.call(t, relationChange46, in, 200)
	q := object{"resultAction": "CREATE", "employmentNo": in["employmentNo"], "requestId": in["requestId"]}
	a.checker.call(t, comparePath, q, 403)
	result := a.reader.call(t, comparePath, q, 200)
	require.Equal(t, draft["caseId"], result["result"].(object)["caseId"])
	require.NotContains(t, result, "employee")
	require.NotContains(t, result, "draft")
}

// TestPERPage0005MoveCancel 另一人能看取消依据，首签人不能再次提出或自己确认。
func TestPERPage0005MoveCancel(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.grantRace45(t)
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	sent := a.send7(t, postChange45, a.partInput7(true))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	cancel := cancel0017(ready, "CANCEL")
	approvalConfirm(t, a.checker, cancel)
	// 等待复核时保留独立的执行入口，原单仍然有效。
	row := pageList1(t, a.officer, "moves", object{"tab": "待生效"})
	require.Contains(t, row["actions"], "CONFIRM_CANCEL")
	require.NotContains(t, row["actions"], "REQUEST_CANCEL")
	out := a.officer.call(t, comparePath, revisionBody(row), 200)
	require.NotContains(t, out, "draft")
	require.Equal(t, cancel["reason"], out["comparison"].(object)["cancelReason"])
	require.NotEmpty(t, out["comparison"].(object)["lockCheck"])
}

// TestPERPage0005MoveLockReview 锁期覆盖实际改写区间后，不能仍提示确认生效。
func TestPERPage0005MoveLockReview(t *testing.T) {
	a, segment := endReady45(t)
	sent := a.send7(t, postEnd45, a.end45(segment, a.date7(2)))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.lockEnd45(t, fmt.Sprint(sent["caseId"]), a.date7(3))
	page := a.officer.call(t, "enterprise-personnel/moves/list", object{"tab": "待生效"}, 200)
	row := page["items"].([]any)[0].(object)
	require.Contains(t, row["actions"], "BLOCK")
	require.NotContains(t, row["actions"], "APPLY")
	out := a.officer.call(t, comparePath, revisionBody(row), 200)
	detail := out["comparison"].(object)
	require.Equal(t, "锁定期冲突", detail["lockCheck"])
	require.NotEmpty(t, detail["lockPeriods"])
}

// TestPERPage0005MoveConflict 同工作两份草稿不互斥，送审后只返回本人可见的在途单。
func TestPERPage0005MoveConflict(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.term7(t, "relation_change")
	a.advance7(t, 1)
	in := a.action7(1)
	in["relation"], in["occupy"] = "LABOR", true
	draft := a.reader.call(t, relationChange46, in, 200)
	in["requestId"] = rand.Text()
	sent := a.send7(t, relationChange46, in)
	// 另一审批人没有原稿编辑权。
	q := revisionBody(draft)
	a.checker.call(t, comparePath, q, 403)
	out := a.reader.call(t, comparePath, q, 200)
	require.Equal(t, []any{sent["caseId"]}, out["comparison"].(object)["conflicts"])
	require.Contains(t, fmt.Sprint(out["comparison"].(object)["checks"]), "审批中")
}

// TestPERPage0005MoveSaved 保存和删除后按原受理人及原请求号回查，不能借回执读取正文。
func TestPERPage0005MoveSaved(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.term7(t, "relation_change")
	a.advance7(t, 1)
	in := a.action7(1)
	in["relation"], in["occupy"] = "LABOR", true
	draft := a.reader.call(t, relationChange46, in, 200)
	q := revisionBody(draft)
	in["requestId"], in["reason"] = rand.Text(), "合成更正"
	q["relation"] = in
	saved := a.reader.call(t, pageRevisionPath+"save", q, 200)
	checkMoveResult(t, a, saved, object{"requestId": in["requestId"], "resultAction": "SAVE"})
	// 作废后仍可核对已完成的删除请求。
	v := revisionBody(saved)
	v["requestId"], v["confirm"] = rand.Text(), true
	closed := a.reader.call(t, pageRevisionPath+"void", v, 200)
	checkMoveResult(t, a, closed, object{"requestId": v["requestId"], "resultAction": "VOID"})
}

// checkMoveResult 当前回执仅有动作产生的版本与定位。
func checkMoveResult(t *testing.T, a *formalMove7, row, q object) {
	for _, key := range []string{"caseId", "revisionId", "revisionNo"} {
		q[key] = row[key]
	}
	a.checker.call(t, comparePath, q, 403)
	out := a.reader.call(t, comparePath, q, 200)
	require.Equal(t, row["version"], out["result"].(object)["version"])
	require.NotContains(t, out, "draft")
}

// TestPERPage0005MoveExempt 原经办能够继续填写原免占说明，其他人不得借定位解封。
func TestPERPage0005MoveExempt(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.term7(t, "relation_change")
	a.advance7(t, 1)
	in := a.action7(1)
	in["relation"], in["occupy"], in["exemptReason"] = "LABOR", false, "合成劳务免占的原说明"
	draft := a.reader.call(t, relationChange46, in, 200)
	q := revisionBody(draft)
	a.checker.call(t, comparePath, q, 403)
	out := a.reader.call(t, comparePath, q, 200)
	require.Equal(t, in["exemptReason"], out["draft"].(object)["relation"].(object)["exemptReason"])
}
