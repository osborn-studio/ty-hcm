// 入职审批只从当前待办实际选中的授权读取安排和证件。
package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// approvalTerms5 除审批必看项，另授予门店和证件类型。
func approvalTerms5(items []object) []object {
	for _, v := range items {
		if v["action"] == "approve" {
			f := v["profile"].(object)["fields"].(object)
			f["store"], f["identity.kind"] = []string{"read"}, []string{"read"}
		}
	}
	return items
}

// TestPERPage0005Approval 已完成本人填报的待审单不得显示成代录未确认。
func TestPERPage0005Approval(t *testing.T) {
	x, q := contactPage4(t, formalOptions0037{Extend: approvalTerms5})
	p := x.checker.call(t, verifyPath+"read", q, 200)
	require.Equal(t, "SELF", p["mode"])
	require.Equal(t, "本人已提交", p["confirmation"])
	require.Equal(t, x.person.Identity, p["identityNumber"])
	require.Equal(t, "CN_ID", p["identityKind"])
	require.Equal(t, "6300.00", p["arrangement"].(object)["salary"])
	require.Equal(t, "4001", p["arrangement"].(object)["store"])
	require.Equal(t, "一店", p["names"].(object)["store"])
	// 不串用经办授权或公开核验专用资料。
	require.Empty(t, p["values"])
	require.NotContains(t, p, "phone")
	require.NotContains(t, p["arrangement"], "payGroup")
	require.NotContains(t, x.reader.call(t, verifyPath+"read", q, 403), "identityNumber")
}

// TestPERPage0005ApprovalMinimal 仅有必看项的审批人看不到其他安排及证件类别。
func TestPERPage0005ApprovalMinimal(t *testing.T) {
	x, q := contactPage4(t, formalOptions0037{})
	p := x.checker.call(t, verifyPath+"read", q, 200)
	require.Equal(t, x.person.Identity, p["identityNumber"])
	require.NotContains(t, p, "identityKind")
	require.Equal(t, "6300.00", p["arrangement"].(object)["salary"])
	require.NotContains(t, p["arrangement"], "store")
	require.Empty(t, p["names"])
}
