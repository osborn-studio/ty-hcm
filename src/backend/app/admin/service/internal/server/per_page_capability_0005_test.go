// 用同一个选账会话核对列表入口和当前工作可用的异动、离职动作。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// workCatalog5 转正、晋升和离职各需单独授权，不能从办理入职推导。
func workCatalog5(items []object) []object {
	items = transferActions47(moveCatalog7(items))
	stores := items[0]["objects"].([]object)
	for _, action := range []string{"regularize", "promote", "exit"} {
		items = moveCatalogAdd(items, stores, action, moveEdit7("term", false))
	}
	return items
}

// workObjects5 按接口原样取出指定动作的全部对象，确保没有返回其他门店。
func workObjects5(reply object, action string) []string {
	var out []string
	for _, v := range reply["items"].([]any) {
		row := v.(object)
		if row["action"] == action {
			out = append(out, row["objectId"].(string))
		}
	}
	return out
}

// TestPERPage0005CapabilityWork 两种协商版本都返回已获权的发起动作。
func TestPERPage0005CapabilityWork(t *testing.T) {
	a := beginMoveWithCatalog45(t, formalApplicant0037{Name: "合成列表经办"}, func(items []object) []object { return dailyCatalog61(workCatalog5(items)) })
	actions := []string{"regularize", "promote", "transfer", "pay_change", "secondment", "relation_change", "exit"}
	for _, action := range actions {
		a.grant7(t, a.reader, action, "a")
	}
	perDirect(t, a.fixture, a.maker.User.UserID, "handle")
	page := a.reader.call(t, perCapabilitiesPath, nil, 200)
	version, code := entryGet(t, a.reader, perCapabilitiesPath, "1")
	require.Equal(t, 200, code)
	// 详情按具体员工状态收窄，返回的办理对象必须与菜单一致。
	_, row := detailRow5(t, a.formal0037, "合成列表经办")
	for _, action := range actions {
		require.Equal(t, []string{"a"}, workObjects5(page, action), action)
		require.Equal(t, []string{"a"}, workObjects5(version, action), action)
		if action != "regularize" {
			require.Equal(t, "a", row["actionObjects"].(object)[action], action)
		}
	}
}

// TestPERPage0005CapabilityNone 只有名册查看权限时不返回异动和离职发起资格。
func TestPERPage0005CapabilityNone(t *testing.T) {
	f := personnelFixture(t, workCatalog5)
	user := entryUser(t, f)
	checkPERProjection(t, user.call(t, perCapabilitiesPath, nil, 200), "roster")
}

// TestPERPage0005CapabilityPartial 发起只限二店，一店另有同类审批权也不得拼接。
func TestPERPage0005CapabilityPartial(t *testing.T) {
	f := personnelFixture(t, workCatalog5)
	id, login := bindEditor(t, f)
	perDirect(t, f, id, "transfer_approve")
	for _, act := range []string{"exit", "transfer"} {
		q := directRequest(t, f, id, "GRANT")
		q["itemId"], q["objectId"] = "per."+act, "b"
		grantDocument(t, directApproval(t, f, q))
		directCommit(t, f, q)
	}
	// 能力提示只能给出本人的目录对象号。
	out := perLoginHTTP(t, f, login).call(t, perCapabilitiesPath, nil, 200)
	require.Equal(t, []string{"b"}, workObjects5(out, "transfer"))
	require.Equal(t, []string{"b"}, workObjects5(out, "exit"))
	require.Empty(t, workObjects5(out, "promote"))
}
