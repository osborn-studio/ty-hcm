// 离职页从真实工作、关联单和逐项责任人读取获权内容。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

// TestPERPage0005ExitLink 改动待批时主单保留原截止，只有申请人可撤回改动。
func TestPERPage0005ExitLink(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pageExitCatalog1})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.issue52(t)
	next := a.last.AddDate(0, 0, 1).Format(time.DateOnly)
	q := entryAction(a.ready, "RESCHEDULE_EXIT")
	q["exitChange"], q["reason"] = object{"lastDay": next}, "本次合成调期"
	ap := approvalConfirm(t, a.reader, q)
	row := pageList1(t, a.reader, "exits", object{})
	checkExitScopes5(t, a.reader)
	require.Equal(t, a.today0037(), row["businessDay"])
	require.Equal(t, a.last.Format(time.DateOnly), row["effectiveOn"])
	// 保留原单定位，改期有自己的撤回目标。
	item := row["linked"].([]any)[0].(object)
	require.Equal(t, ap["caseId"], item["caseId"])
	require.Equal(t, next, item["lastDay"])
	require.Equal(t, true, item["active"])
	require.NotContains(t, item["actions"], "WITHDRAW")
	a.grant52(t, x.maker.User.UserID, "exit_withdraw")
	granted := pageList1(t, a.reader, "exits", object{})
	require.Contains(t, granted["linked"].([]any)[0].(object)["actions"], "WITHDRAW")
	require.NotContains(t, row["actions"], "CONFIRM_EXIT")
}

// TestPERPage0005ExitOptions 只有在本店有权发起离职才可查询交接责任人。
func TestPERPage0005ExitOptions(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: exitCatalog4})
	job := x.employ0037(t, formalApplicant0037{})
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	x.day = x.today0037()
	_, row := detailRow5(t, x, x.person.Name)
	require.NotContains(t, row, "exitOptions")
	x.prepareExit52(t, job)
	// 岗位安排起日也是首笔生效日。
	_, row = detailRow5(t, x, x.person.Name)
	opts := row["exitOptions"].(object)
	require.Equal(t, x.today0037(), opts["businessDay"])
	require.Equal(t, job.ValidFrom.Format(time.DateOnly), opts["latestChange"])
	owner := opts["owners"].([]any)[0].(object)
	require.NotEmpty(t, owner["owner"])
	require.NotEmpty(t, owner["name"])
}

// TestPERPage0005ExitFollowup 本人单项分配不等于整单交接权限。
func TestPERPage0005ExitFollowup(t *testing.T) {
	c := followupIssue51(t)
	q := c.issueInput50(t)
	q["handovers"] = []object{{"title": "交还钥匙", "owner": "m2", "completed": false, "note": "验收后归档"}}
	draft := c.reader.call(t, issuePath50, q, 200)
	sent := approvalConfirm(t, c.reader, approvalAction(draft, "SUBMIT"))
	ready := approvalConfirm(t, c.checker, approvalAction(sent, "APPROVE"))
	c.actualCut51(t)
	approvalConfirm(t, c.officer, entryAction(ready, "CONFIRM_EXIT"))
	query := object{"caseId": draft["caseId"]}
	// 接手人有单项读权，不得拿到其他人安排或办理能力。
	item := exitFollowup51(t, c.checker, query, "1")
	checkOwnerOnly5(t, item, postFollowup38(t, c.checker, followupCall38{"detail", query}, 200))
	perDirect(t, c.fixture, c.account, "handle")
	item = exitFollowup51(t, c.checker, query, "1")
	require.Contains(t, item["actions"], "CLOSE")
	require.Equal(t, "交还钥匙", item["title"])
	require.Equal(t, "验收后归档", item["note"])
	require.NotEmpty(t, item["ownerName"])
	detail := postFollowup38(t, c.checker, followupCall38{"detail", query}, 200)
	require.Equal(t, item["id"], detail["handovers"].([]any)[0].(object)["followupId"])
}

// checkOwnerOnly5 未获整单授权时既不读原稿，也不列改派候选。
func checkOwnerOnly5(t *testing.T, item, detail object) {
	t.Helper()
	require.Empty(t, detail["handovers"])
	require.Empty(t, item["note"])
	require.Empty(t, item["candidates"])
	require.Empty(t, item["actions"])
}

// checkExitScopes5 对有权的离职行给出筛选编号和目录名。
func checkExitScopes5(t *testing.T, f *fixture) {
	t.Helper()
	out := f.call(t, "enterprise-personnel/exits/list", object{}, 200)
	require.NotEmpty(t, out["scopes"])
	pair := out["scopes"].([]any)[0].(object)
	require.Equal(t, "co1", pair["company"])
	require.Equal(t, "4001", pair["store"])
	require.NotEmpty(t, pair["storeName"])
	require.NotEmpty(t, pair["companyName"])
}

// TestPERPage0005ExitResult 确认离职与实际处置分开核验，无核对结果不得报已结清。
func TestPERPage0005ExitResult(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pageExitCatalog1})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	// 默认夹具两位经办同名，分别命名以核实实际确认人。
	x.db.Client.User.UpdateOneID(uint32(x.account.(float64))).SetRealname("合成确认人").ExecX(x.ctx)
	a.grant52(t, x.account, "confirm_exit")
	a.issue52(t)
	before := pageList1(t, a.reader, "exits", object{})
	require.NotContains(t, before, "purgeOn")
	require.NotContains(t, before, "handledBy")
	a.confirm51(t)
	row := pageList1(t, a.reader, "exits", object{})
	require.Equal(t, "已离职", row["tab"])
	require.Equal(t, "合成确认人", row["handledBy"])
	require.NotEqual(t, row["owner"], row["handledBy"])
	require.Equal(t, "还没核对", row["purgeHold"])
	require.NotContains(t, row, "purgeOn")
}

// TestPERPage0005ExitReplace 只有核实过原提交人永久失权的获权同店经办可申请替代。
func TestPERPage0005ExitReplace(t *testing.T) {
	a := verified0054(t)
	row := pageList1(t, a.officer, "exits", object{})
	require.Contains(t, row["actions"], "EXIT_REPLACE")
	sent := approvalConfirm(t, a.officer, entryAction(a.ready, "EXIT_REPLACE"))
	// 同一原单在办期间不重复申请，不允许确认或改期。
	current := pageList1(t, a.officer, "exits", object{})
	require.NotContains(t, current["actions"], "EXIT_REPLACE")
	require.NotContains(t, current["actions"], "CONFIRM_EXIT")
	require.NotContains(t, current["actions"], "RESCHEDULE_EXIT")
	link := current["linked"].([]any)[0].(object)
	require.Equal(t, "EXIT_REPLACE", link["kind"])
	require.Equal(t, sent["caseId"], link["caseId"])
	require.Equal(t, true, link["active"])
}

// TestPERPage0005ExitChecklist 已批的原清单包含送审前即办结的项目，不虚构待办行号。
func TestPERPage0005ExitChecklist(t *testing.T) {
	c := followupIssue51(t)
	q := c.issueInput50(t)
	q["handovers"] = []object{{"title": "交还钥匙", "owner": "m2", "completed": true, "note": "合成验收"}}
	draft := c.reader.call(t, issuePath50, q, 200)
	sent := approvalConfirm(t, c.reader, approvalAction(draft, "SUBMIT"))
	ready := approvalConfirm(t, c.checker, approvalAction(sent, "APPROVE"))
	perDirect(t, c.fixture, c.account, "handle")
	query := object{"caseId": draft["caseId"]}
	before := postFollowup38(t, c.checker, followupCall38{"detail", query}, 200)
	// 已核完的原事项不应冒用其他跟进件的编号。
	require.NotEmpty(t, before["handovers"])
	row := before["handovers"].([]any)[0].(object)
	require.Equal(t, "交还钥匙", row["title"])
	require.Equal(t, true, row["completed"])
	require.NotContains(t, row, "followupId")
	require.NotEmpty(t, row["ownerName"])
	require.Equal(t, "合成验收", row["note"])
	// 已完成清单和真正生成的跟进件分开。
	c.actualCut51(t)
	approvalConfirm(t, c.officer, entryAction(ready, "CONFIRM_EXIT"))
	after := postFollowup38(t, c.checker, followupCall38{"detail", query}, 200)
	require.Equal(t, before["handovers"], after["handovers"])
}
