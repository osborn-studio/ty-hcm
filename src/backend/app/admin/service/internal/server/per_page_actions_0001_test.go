// 核验完整性、本人办理权限和资料版同实际受理入口逐项对照。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPERPage0001Submit 同一人同一单只在完成资料核验后允许送审。
func TestPERPage0001Submit(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	v := x.fill0037(t, x.register0037(t))
	before := pageList1(t, x.reader, "entries", object{})
	require.NotContains(t, before["actions"], "SUBMIT")
	require.Contains(t, before["actions"], "VERIFY")
	v.verifyAllEntries37(t)
	v.refresh0037(t)
	// 核验后更换资料版、经办和审批权限均不得借用旧单。
	after := pageList1(t, x.reader, "entries", object{})
	require.Contains(t, after["actions"], "SUBMIT")
	sent := approvalConfirm(t, x.reader, approvalAction(v.draft, "SUBMIT"))
	pending := pageList1(t, x.reader, "entries", object{})
	require.NotContains(t, pending["actions"], "APPROVE")
	x.reader.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
}

// TestPERPage0001Field 职责收紧后工号列、搜索和快照一起失效。
func TestPERPage0001Field(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	a.sent52(t)
	const path = approvalPath + "desk"
	q := object{"tab": "pending", "matter": "员工离职"}
	out := a.checker.call(t, path, q, 200)
	require.Equal(t, "1", out["total"])
	row := out["items"].([]any)[0].(object)
	require.NotEmpty(t, row["employeeName"])
	require.NotEmpty(t, row["staffNo"])
	// 实际审批人仍有审批权，只收回非必看的工号。
	m := matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}
	m.fields["approvalView"]["staffNo"] = "none"
	m.save(t, a.approvalEnv)
	hidden := a.checker.call(t, path, q, 200)
	require.NotContains(t, hidden["items"].([]any)[0].(object), "staffNo")
	require.NotEqual(t, out["snapshot"], hidden["snapshot"])
	q["keyword"] = row["staffNo"]
	require.Equal(t, "0", a.checker.call(t, path, q, 200)["total"])
}
