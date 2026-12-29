// 从真实待办打开单据，对照申请及审批依据，接收步仍按四项独立投影。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPERPage0005Profile 仅本步审批人可以核实新旧资料及本次证明。
func TestPERPage0005Profile(t *testing.T) {
	x := materialSession26(t)
	old := document0037(71)
	tc := identityCase26{field: "ID", kind: "CN_ID", value: document0037(90)}
	job := x.employ0037(t, formalApplicant0037{Name: "合成改证", Identity: old})
	out, receipt := x.submitMaterial26(t, job.PersonID, tc, draftImage(t))
	q := compareQuery(out)
	x.reader.call(t, comparePath, q, 403)
	d := x.checker.call(t, comparePath, q, 200)["comparison"].(object)
	// 不能用经办上传页的本地回执解决跨账号的证明查阅。
	require.Equal(t, old, d["before"].(object)["identity.number"])
	require.Equal(t, tc.value, d["after"].(object)["identity.number"])
	require.Equal(t, tc.kind, d["after"].(object)["identity.kind"])
	require.Equal(t, "本人提交资料更正", d["reason"])
	require.Equal(t, receipt["assetId"], d["proof"].(object)["assetId"])
	require.Equal(t, receipt["assetEdition"], d["proof"].(object)["edition"])
	require.Contains(t, d["actions"], "APPROVE")
	require.NotContains(t, d, "cardCheck")
}

// TestPERPage0005EntryApproval 终审可以核对编制和工号，不能看到工资卡。
func TestPERPage0005EntryApproval(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	_, self := x.selfOpen0035(t, x.register0037(t))
	employeeSubmit36(t, x, self)
	own := taskEntry36(t, x.reader, "mine")
	view := x.reader.call(t, verifyPath+"read", object{"caseId": own["caseId"], "purpose": "VERIFY"}, 200)
	verifyPage36(t, x.reader, view)
	sent := approvalConfirm(t, x.reader, approvalAction(own, "SUBMIT"))
	// 审批页必须重新按当前候选和修订计算。
	d := x.checker.call(t, comparePath, compareQuery(sent), 200)["comparison"].(object)
	require.Equal(t, []any{"APPROVE", "RETURN"}, d["actions"])
	require.Equal(t, "已预留工号名额", d["numberCheck"])
	require.Len(t, d["posts"], 1)
	require.Equal(t, "合成店员", d["posts"].([]any)[0].(object)["position"])
	require.NotContains(t, d, "bank.number")
}

// TestPERPage0005Desk 审批待办携带事项、定位及限定在获权列表中的门店选项。
func TestPERPage0005Desk(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{Name: "合成兼岗员工"})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	sent := a.part7(t, true)
	page := a.checker.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	row := page["items"].([]any)[0].(object)
	require.Equal(t, sent["caseId"], row["caseId"])
	require.Equal(t, "MOVE", row["kind"])
	require.Equal(t, sent["revisionId"], row["revisionId"])
	require.Equal(t, row["storeName"], page["stores"].(object)["4001"])
	require.NotContains(t, row, "personId")
}

// TestPERPage0005OpeningDesk 只给有启用核对授权的人实际对象号。
func TestPERPage0005OpeningDesk(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: dailyCatalog61})
	q := object{"tab": "pending"}
	require.Empty(t, x.checker.call(t, approvalPath+"desk", q, 200)["openingObjects"])
	openingGrant60(t, x)
	page := x.checker.call(t, approvalPath+"desk", q, 200)
	require.Contains(t, page["openingObjects"], "a")
}

// TestPERPage0005CardDesk 当前核对人从工作台拿到正确定位，失权和经办账号均拿不到。
func TestPERPage0005CardDesk(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	q := object{"tab": "pending", "matter": "银行卡核对"}
	desk := func(f *fixture) object { return f.call(t, approvalPath+"desk", q, 200) }
	require.Empty(t, desk(c.x.reader)["items"])
	page := desk(c.x.checker)
	require.Len(t, page["items"], 1)
	row := page["items"].([]any)[0].(object)
	require.Equal(t, "CARD", row["kind"])
	require.Equal(t, item["personId"], row["personId"])
	require.Equal(t, item["reviewId"], row["resultRef"])
	require.Equal(t, item["generation"], row["generation"])
	// 入池后撤权也不能保留数量。
	revokeCardGrant27(t, c.x, "checker", cardGrants27{checker: c.checkGrant})
	require.Empty(t, desk(c.x.checker)["items"])
}

// TestPERPage0005CardBefore 原卡只在获权核看新照时对照，列表不返回原卡。
func TestPERPage0005CardBefore(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	q := object{"personId": item["personId"], "reviewId": item["reviewId"], "generation": item["generation"]}
	require.NotContains(t, item, "oldNumber")
	c.x.reader.call(t, cardPath27+"photo", q, 403)
	v := c.x.checker.call(t, cardPath27+"photo", q, 200)
	require.Equal(t, "合成银行", v["oldBank"])
	require.Equal(t, "000012345678", v["oldNumber"])
	require.NotEqual(t, v["number"], v["oldNumber"])
}

// TestPERPage0005Changes 退回后改生效日期，终审只能看到获权差异项。
func TestPERPage0005Changes(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{Name: "合成复提交"})
	a.post7(t, 4001, true)
	a.assignment7(t, false)
	a.advance7(t, 1)
	back := approvalAction(a.part7(t, true), "RETURN")
	back["reason"] = "请重新核实兼岗日期"
	q := revisionBody(approvalConfirm(t, a.checker, back))
	in := a.partInput7(true)
	in["effectiveOn"] = a.date7(2)
	q["assignment"] = in
	// 新提交的审批人仍须实际在池。
	saved := a.reader.call(t, pageRevisionPath+"save", q, 200)
	sent := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	d := a.checker.call(t, comparePath, compareQuery(sent), 200)["comparison"].(object)
	require.Equal(t, []any{"date"}, d["changedFields"])
}
