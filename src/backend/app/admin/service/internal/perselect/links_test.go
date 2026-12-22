// 按稳定来源与真实依赖判定，拒绝通过重排消除冲突。
package perselect

import (
	"reflect"
	"testing"
)

// TestPERImportApplyLinks 先按来源版本核实重复，再检查跨人和依赖。
func TestPERImportApplyLinks(t *testing.T) {
	rows := []Link{
		{"P1", "", "人员", "A", "v1"}, {"P1", "J1", "雇佣", "B", "v1"}, {"P1", "J1", "任职", "C", "v1"},
		{"P2", "J2", "雇佣", "D", "v1"}, {"P3", "J3", "任职", "E", "v1"},
		{"P4", "J4", "雇佣", "F", "v1"}, {"P5", "J4", "任职", "G", "v1"}}
	want := map[int]string{3: "MISSING_PERSON", 4: "MISSING_JOB", 5: "CROSS_PERSON", 6: "CROSS_PERSON"}
	if got := Conflicts(rows); !reflect.DeepEqual(got, want) {
		t.Fatal("依赖检查", got)
	}
	// 同一个来源记录重排到另一个人仍然是重复。
	rows = append(rows, Link{"P2", "", "人员", "A", "v1"})
	got := Conflicts(rows)
	if got[0] != "DUPLICATE" || got[7] != "DUPLICATE" {
		t.Fatal("重复行未双向标记", got)
	}
	rows = append(rows, Link{"P2", "", "人员", "A", "v2"})
	got = Conflicts(rows)
	if got[0] != "VERSION" || got[7] != "VERSION" || got[8] != "VERSION" {
		t.Fatal("版本冲突未覆盖", got)
	}
}

// TestPERImportApplyOrder 原始表次序不决定依赖是否完整。
func TestPERImportApplyOrder(t *testing.T) {
	rows := []Link{{"P1", "J1", "任职", "A", "1"}, {"P1", "J1", "雇佣", "A", "1"}, {"P1", "", "人员", "A", "1"}}
	if got := Conflicts(rows); len(got) > 0 {
		t.Fatal("完整依赖被拒", got)
	}
}
