// 入职单按本人、经办和独立审批三个登录分别验证。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// pageCatalog3 只给经办的本次核验加用工安排读取权。
func pageCatalog3(rows []object) []object {
	for _, row := range rows {
		if row["action"] != "verify" {
			continue
		}
		fields := row["profile"].(object)["fields"].(object)
		for _, k := range []string{"company", "store", "position", "relation", "department", "date", "supervisor", "salary", "payGroup", "balance"} {
			fields[k] = []string{"read"}
		}
	}
	return rows
}

// TestPERPage0003EntrySelf 本人只能看到本人安排、公开进度和办理记录。
func TestPERPage0003EntrySelf(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	f := e.prepareSelf(t)
	page := e.selfView(t, f)
	offer := page["offer"].(object)
	for _, key := range []string{"payGroup", "balance", "capacity", "opinion", "duplicate", "recognizedValues"} {
		require.NotContains(t, offer, key)
		require.NotContains(t, page, key)
	}
	require.Contains(t, offer, "names")
	require.Equal(t, "一店", offer["names"].(object)["store"])
	require.NotEmpty(t, page["records"])
	require.NotEmpty(t, page["handler"])
	require.Equal(t, "SELF", page["mode"])
}

// TestPERPage0003EntryHR 核验使用发单时密封的安排和当时的组织名。
func TestPERPage0003EntryHR(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pageCatalog3})
	x.prepareApplicant0037(t, formalApplicant0037{})
	_, self := x.selfOpen0035(t, x.register0037(t))
	employeeSubmit36(t, x, self)
	id := taskEntry36(t, x.reader, "mine")["caseId"]
	page := x.reader.call(t, verifyPath+"read", object{"caseId": id, "purpose": "VERIFY"}, 200)
	// 安排与名称都应按核验授权投影。
	require.Contains(t, page, "arrangement")
	offer := page["arrangement"].(object)
	require.Equal(t, "6300.00", offer["salary"])
	require.NotEmpty(t, offer["payGroup"])
	require.Equal(t, "合成店员", page["names"].(object)["position"])
	require.NotEmpty(t, page["names"].(object)["supervisor"])
	require.NotEmpty(t, page["handler"])
	require.NotEmpty(t, page["progress"])
	require.NotEmpty(t, page["records"])
}

// TestPERPage0003EntryApproval 审批看核验结果，卡、识别值和其他材料原文均不可见。
func TestPERPage0003EntryApproval(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	_, self := x.selfOpen0035(t, x.register0037(t))
	employeeSubmit36(t, x, self)
	own := taskEntry36(t, x.reader, "mine")
	view := x.reader.call(t, verifyPath+"read", object{"caseId": own["caseId"], "purpose": "VERIFY"}, 200)
	verifyPage36(t, x.reader, view)
	approvalConfirm(t, x.reader, approvalAction(own, "SUBMIT"))
	page := x.checker.call(t, verifyPath+"read", object{"caseId": own["caseId"], "purpose": "APPROVAL"}, 200)
	require.Empty(t, page["values"])
	require.NotContains(t, page, "recognizedValues")
	require.Len(t, page["originals"], 1)
	require.Equal(t, "已核验", page["bankVerification"])
	require.NotEmpty(t, page["records"])
}
