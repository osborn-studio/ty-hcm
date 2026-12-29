// 图 24 审批联系方式只随本次独立授权出现。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// contactCatalog4 只给审批动作补可选手机号的查看权。
func contactCatalog4(items []object) []object {
	// 不改变原必看项和其他动作的资料权限。
	for _, item := range items {
		if item["action"] == "approve" {
			item["profile"].(object)["fields"].(object)["phone"] = []string{"read"}
		}
	}
	return items
}

// contactPage4 从本人填写、逐项核验到送审，使用当前待办读取。
func contactPage4(t *testing.T, options formalOptions0037) (*formal0037, object) {
	t.Helper()
	x := startFormalWith0037(t, options)
	x.prepareApplicant0037(t, formalApplicant0037{})
	v := x.fill0037(t, x.register0037(t))
	v.verifyAllEntries37(t)
	v.refresh0037(t)
	// 经办本人不能用审批用途获取联系方式。
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	q := object{"caseId": sent["caseId"], "purpose": "APPROVAL"}
	x.reader.call(t, verifyPath+"read", q, 403)
	return x, q
}

// TestPERPage0004Contact 初始矩阵允许审批人查看姓名、手机号，收紧门店设置即时生效。
func TestPERPage0004Contact(t *testing.T) {
	x, q := contactPage4(t, formalOptions0037{Extend: contactCatalog4})
	page := x.checker.call(t, verifyPath+"read", q, 200)
	require.Equal(t, x.person.Name, page["employeeName"])
	require.Equal(t, x.person.Phone, page["phone"])
	require.Empty(t, page["values"])
	require.NotContains(t, page, "recognizedValues")
	// 只关掉手机号，原件和姓名仍然可读。
	m := matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}
	m.fields["approvalView"]["phone"] = "none"
	m.saveFor(t, x.approvalEnv, x.person.Company)
	hidden := x.checker.call(t, verifyPath+"read", q, 200)
	require.Equal(t, x.person.Name, hidden["employeeName"])
	require.NotContains(t, hidden, "phone")
}

// TestPERPage0004ContactGrant 只有必看项的审批授权不能靠初始矩阵获取额外资料。
func TestPERPage0004ContactGrant(t *testing.T) {
	x, q := contactPage4(t, formalOptions0037{})
	page := x.checker.call(t, verifyPath+"read", q, 200)
	require.Equal(t, x.person.Name, page["employeeName"])
	require.NotContains(t, page, "phone")
}
