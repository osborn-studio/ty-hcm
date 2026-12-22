// 目录角色只替换通用成员关系，账套投影由业务分配维护。
package directory

import (
	"slices"
	"testing"
)

// TestEditorRetain 只补回已存在的受管投影。无效大编号不应截断为已知角色。
func TestEditorRetain(t *testing.T) {
	chosen := []uint32{4, 4, 2, 98}[:3]
	now := []uint32{1, 2, 3, 5, 3}
	all := []int64{2, 3, 7, 1<<32 + 5, -1}
	got := retainAssignments(chosen, now, all)
	if !slices.Equal(got, []uint32{4, 4, 2, 3}) {
		t.Fatal("覆盖或增加了非本次分工", got)
	}
	if !slices.Equal(chosen[:4], []uint32{4, 4, 2, 98}) || !slices.Equal(now, []uint32{1, 2, 3, 5, 3}) || !slices.Equal(all, []int64{2, 3, 7, 1<<32 + 5, -1}) {
		t.Fatal("输入列表被修改")
	}
}
