// 通过同一登录会话比较新菜单、原协商结果和本人专用登录。
package server_test

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// pageRoutes1 只读取服务端实际下发的父子关系。
func pageRoutes1(root object) map[string]string {
	out := map[string]string{}
	var visit func(object)
	visit = func(parent object) {
		// 记录直属父菜单，避免把同级项误认为分组。
		rows, _ := parent["children"].([]any)
		for _, raw := range rows {
			child := raw.(object)
			out[child["name"].(string)] = parent["name"].(string)
			visit(child)
		}
	}
	visit(root)
	return out
}

// TestPERPage0001SelfMenu 专用会话不能借菜单读取原有权限，在职会话保留原入口。
func TestPERPage0001SelfMenu(t *testing.T) {
	for _, only := range []bool{true, false} {
		f, e := entryAccount24(t, only)
		routes := pageRoutes1(entryRoot(t, f, "3"))
		require.Contains(t, routes, "MyEntry")
		// 只有普通会话保留组织和工作台。
		if only {
			require.Len(t, routes, 1)
			continue
		}
		require.Contains(t, routes, "WorkspaceHome")
		f.db.Client.HcmPerEntryAccess.UpdateOne(e).SetState("INVALID").ExecX(viewer.NewSystemViewerContext(t.Context()))
		require.NotContains(t, pageRoutes1(entryRoot(t, f, "3")), "MyEntry")
	}
}

// TestPERPage0001Menu 按真实独立授权核对分组和撤权。
func TestPERPage0001Menu(t *testing.T) {
	f := perFixture(t)
	id, login := bindEditor(t, f)
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	grant := perDirect(t, f, id, "entry")
	staff := perLoginHTTP(t, f, login)
	old := entryRoot(t, staff, "1")
	menus := pageRoutes1(entryRoot(t, staff, "3"))
	require.Equal(t, "PersonnelRelations", menus["PersonnelEntry"])
	require.NotContains(t, menus, "PersonnelRoster")
	require.NotContains(t, menus, "PersonnelDetail")
	// 兼容头与未声明版本保持原样。
	require.Equal(t, old, entryRoot(t, staff, "1"))
	require.Equal(t, entryRoot(t, staff), entryRoot(t, staff, "3", "3"))
	revokeEntry(t, f, id, grant)
	require.NotContains(t, pageRoutes1(entryRoot(t, staff, "3")), "PersonnelEntry")
}
