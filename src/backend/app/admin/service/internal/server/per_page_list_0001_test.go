// 三类页面从正式发起、送审和批准回执读取同一份授权名单。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// pageList1 使用页面真实请求并检查每页总数和页签共用一套分类。
func pageList1(t *testing.T, f *fixture, kind string, q object) object {
	t.Helper()
	out := f.call(t, "enterprise-personnel/"+kind+"/list", q, 200)
	require.Equal(t, "1", out["total"])
	require.NotEmpty(t, out["snapshot"])
	row := out["items"].([]any)[0].(object)
	require.Equal(t, "1", out["counts"].(object)[row["tab"].(string)])
	require.Equal(t, "1", out["counts"].(object)["全部"])
	require.NotEmpty(t, row["caseId"])
	require.NotEmpty(t, row["storeName"])
	return row
}

// TestPERPage0001Entry 正式核验后只支持完整姓名，翻页必须重新核对授权快照。
func TestPERPage0001Entry(t *testing.T) {
	x := startFormal0037(t)
	v := x.fillFormal0037(t, formalApplicant0037{})
	const path = "enterprise-personnel/entries/list"
	row := pageList1(t, x.reader, "entries", object{"tab": "等 HR 核验", "keyword": x.person.Name})
	require.Equal(t, "待核验", row["progress"])
	require.Equal(t, "全职", row["relationName"])
	require.NotEmpty(t, row["employeeName"])
	require.Contains(t, row["actions"], "VERIFY")
	require.Equal(t, "0", x.reader.call(t, path, object{"keyword": "合成"}, 200)["total"])
	// 同一份单据送审会使前一份快照过期。
	snap := x.reader.call(t, path, object{}, 200)["snapshot"]
	approvalConfirm(t, x.reader, approvalAction(v.draft, "SUBMIT"))
	x.reader.call(t, path, object{"page": 2, "snapshot": snap}, 409)
	require.Equal(t, "审批中", pageList1(t, x.reader, "entries", object{})["tab"])
	x.reader.call(t, path, object{"pageSize": 101}, 400)
	x.reader.call(t, path, object{"from": "2026-02-30"}, 400)
}

// TestPERPage0001Move 转正使用本次试用工作的正式工号。
func TestPERPage0001Move(t *testing.T) {
	a := beginMove44(t, formalApplicant0037{TrialDays: 30})
	a.grant44(t, a.reader, "regularize", "a")
	a.grant44(t, a.checker, "term_approve", "a")
	a.rule7(t, "term", "")
	a.advance7(t, 31)
	q := a.action7(32)
	q["kind"] = "PROBATION"
	a.send7(t, movePath44, q)
	row := pageList1(t, a.reader, "moves", object{"moveType": "转正"})
	require.Equal(t, "审批中", row["progress"])
	require.Equal(t, "转正", row["moveType"])
	require.NotContains(t, row["actions"], "APPROVE")
}

// TestPERPage0001Exit 改期不产生第二条离职结果。
func TestPERPage0001Exit(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pageExitCatalog1})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.issue52(t)
	row := pageList1(t, a.reader, "exits", object{"companyKey": "co1"})
	require.Equal(t, "待离职", row["tab"])
	require.Equal(t, "合同到期", row["exitReason"])
	next := a.last.AddDate(0, 0, 1)
	q := entryAction(a.ready, "RESCHEDULE_EXIT")
	q["exitChange"], q["reason"] = object{"lastDay": next.Format("2006-01-02")}, "调整最后工作日"
	approvalConfirm(t, a.reader, q)
	require.Equal(t, row["caseId"], pageList1(t, a.reader, "exits", object{})["caseId"])
}

// TestPERPage0001Desk 审批人和经办人看相同事项，非本店和无权字段不能用于反查。
func TestPERPage0001Desk(t *testing.T) {
	x := startFormal0037(t)
	v := x.fillFormal0037(t, formalApplicant0037{})
	approvalConfirm(t, x.reader, approvalAction(v.draft, "SUBMIT"))
	const path = approvalPath + "desk"
	out := x.checker.call(t, path, object{"tab": "pending"}, 200)
	row := out["items"].([]any)[0].(object)
	require.Equal(t, "员工入职", row["title"])
	require.Equal(t, "审批", row["requiredAction"])
	require.NotEmpty(t, row["submittedAt"])
	require.NotEmpty(t, row["submitter"])
	require.NotEmpty(t, row["storeName"])
	require.NotContains(t, row, "staffNo")
	// 编号或事项不符均不得留下计数。
	filtered := x.checker.call(t, path, object{"storeId": "4002", "matter": "员工入职"}, 200)
	require.Equal(t, "0", filtered["total"])
	require.Equal(t, "0", filtered["pending"])
}

// pageExitCatalog1 只给离职经办动作追加原因读取。
func pageExitCatalog1(items []object) []object {
	items = formalExitCatalog52(items)
	for _, it := range items {
		if it["action"] == "exit" {
			it["profile"].(object)["fields"].(object)["exitReason"] = []string{"read"}
		}
	}
	return items
}
