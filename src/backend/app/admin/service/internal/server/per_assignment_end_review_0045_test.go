// 评审补齐提前结束的跨日首次提交、重提保留原提交日及正式配置锁期。
package server_test

import "testing"

// TestPER0045FormalEndDraftLater 建稿后跨日首次提交刷新摘要，退回重提不覆盖首次提交日。
func TestPER0045FormalEndDraftLater(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	in := a.partInput7(true)
	in["lastDay"] = a.date7(7)
	a.apply7(t, a.send7(t, postChange45, in))
	segment := a.segment7("PART_TIME").SegmentNo
	// 建稿日与首次提交日不同，首次提交必须用提交日更新提交日和摘要。
	a.advance7(t, 2)
	draft := a.reader.call(t, postEnd45, a.end45(segment, a.date7(4)), 200)
	a.advance7(t, 3)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	if sent["state"] != "PENDING" {
		t.Fatal("跨日首次提交未进入审批", sent["state"], sent["issue"])
	}
	// 普通退回自动新稿，之后在所选末日已过时重提仍保留首次提交日。
	back := approvalAction(sent, "RETURN")
	back["reason"] = "请按最新安排重新提交"
	returned := approvalConfirm(t, a.checker, back)
	if returned["state"] != "DRAFT" || returned["revisionNo"] != "2" {
		t.Fatal("退回未生成新稿", returned["state"], returned["revisionNo"])
	}
	a.advance7(t, 5)
	again := approvalConfirm(t, a.reader, approvalAction(returned, "SUBMIT"))
	if again["state"] != "PENDING" {
		t.Fatal("退回重提覆盖了首次提交日或摘要", again["state"], again["issue"])
	}
}
