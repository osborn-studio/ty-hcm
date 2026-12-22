// 跨批次选择不可串用，确认仅采用明确通过的组。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"strings"
	"testing"
)

// independentPeople 为同一门店提供两条不同的可核验原件。
func independentPeople(t *testing.T, m *matchEnv) string {
	t.Helper()
	row := sourceRow()
	row["external"], row["name"], row["verified"] = "0008", "第二人", strings.Repeat("b", 64)
	m.approve(t, "row-b", row)
	return "row-a,1,0007,合成员工\nrow-b,1,0008,第二人"
}

// TestPERImportApplyAppend 选择引用绑定批次，追加和原选择独立。
func TestPERImportApplyAppend(t *testing.T) {
	m := applySession(t)
	rows := independentPeople(t, m)
	q := applyUpload(t, m, applyCSV(rows))
	f := m.reader
	gs := applyGroups(t, f, q)
	selectOne := object{"batch": q, "keys": []any{gs[0].(object)["key"]}}
	ref := f.call(t, importPath+"select", selectOne, 200)["selection"]
	// 重复追加同一键必须失败。
	selectOne["previous"] = ref
	f.call(t, importPath+"select", selectOne, 409)
	selectOne["keys"] = []any{gs[1].(object)["key"]}
	added := f.call(t, importPath+"select", selectOne, 200)
	if added["count"] != float64(2) || added["selection"] == ref {
		t.Fatal("未正确追加")
	}
	verifyOne(t, m, q, rows, ref)
}

// verifyOne 新批次不能复用旧引用，同一批次可以继续选另一个人。
func verifyOne(t *testing.T, m *matchEnv, q object, rows string, ref any) {
	t.Helper()
	f := m.reader
	cmd := applyRequest(q)
	cmd["selection"] = ref
	f.call(t, importPath+"confirm", cmd, 200)
	gs := applyGroups(t, f, q)
	_ = findGroup(t, gs, "ACCEPTED")
	// 再次上传相同内容也必须使用新的选择引用。
	_ = findGroup(t, gs, "ELIGIBLE")
	again := applyUpload(t, m, applyCSV(rows))
	next := applyRequest(again)
	next["selection"] = ref
	f.call(t, importPath+"confirm", next, 409)
	if m.db.Client.HcmCase.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("未选组也受理")
	}
}

// TestPERImportApplyReorder 两个独立来源反向排列后仍只能回到原单。
func TestPERImportApplyReorder(t *testing.T) {
	m := applySession(t)
	rows := independentPeople(t, m)
	a, b, _ := strings.Cut(rows, "\n")
	for _, s := range []string{rows, b + "\n" + a} {
		q := applyUpload(t, m, applyCSV(s))
		m.reader.call(t, importPath+"confirm", applyRequest(q), 200)
		for _, v := range applyGroups(t, m.reader, q) {
			// 两次受理应指向同样的原单。
			if v.(object)["state"] != "ACCEPTED" {
				t.Fatal("丢失关联")
			}
		}
	}
	if m.db.Client.HcmCase.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 2 {
		t.Fatal("乱序重复受理")
	}
}
