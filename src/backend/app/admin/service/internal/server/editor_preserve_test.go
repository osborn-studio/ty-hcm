// 通用角色差量不得覆盖同一账号被账套分配管理的角色。
package server_test

import "testing"

// TestEditorKeepProjection 调整 A 的分配、增加 B 的目录关系，A 仍为受控角色。
func TestEditorKeepProjection(t *testing.T) {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	a, b := enterpriseMemberRole(t, f), secondEditorRole(t, f)
	in := editExisting(t, f, id)
	in["allocations"] = []object{editorAllocation(a, "a")}
	f.call(t, editorPath+"/preview", in, 200)
	f.call(t, editorPath+"/apply", in, 200)
	change := editExisting(t, f, id)
	d := change["directory"].(object)
	d["data"], d["updateMask"] = object{"roleIds": []uint32{b}}, []string{"roleIds"}
	change["allocations"] = []object{editorAllocation(a, "b")}
	f.call(t, editorPath+"/preview", change, 200)
	f.call(t, editorPath+"/apply", change, 200)
	checkSecondScope(t, f, id, a)
	if !memberPair(t, f, object{"id": float64(b)}, object{"id": id}) {
		t.Fatal("未保存通用角色")
	}
}
