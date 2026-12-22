// 预约生效、父级变化、停用和合并目标均按每个分界点重新判定。
package orgperiod

import "testing"

// TestFutureOverlap 父节点未来变更会影响未改动的下级，不能只核对申请当天。
func TestFutureOverlap(t *testing.T) {
	original := group()
	original[1].Until = "2028-05-01"
	// 即使没有新版本接替，父级截止时也应重新校验。
	expect(t, Validate(original, 1), ErrConflict)
	successor := original[1]
	successor.Version = 1
	successor.From, successor.Until = "2028-05-01", ""
	expect(t, Validate(append(original, successor), 1), nil)
	// 父级换牌后原门店必须同步核准归属。
	successor.Brand = "C"
	expect(t, Validate(append(original, successor), 1), ErrConflict)
	successor.Brand = "A"
	// 提前或延后一天衔接分别形成重叠和断档。
	successor.From = "2028-04-30"
	expect(t, Validate(append(original, successor), 1), ErrConflict)
	successor.From = "2028-05-02"
	expect(t, Validate(append(original, successor), 1), ErrConflict)
}

// TestMerge 只有停用的非根组织可合并至同树中启用的其他节点。
func TestMerge(t *testing.T) {
	rows := group()
	rows[3].Status = "OFF"
	expect(t, Validate(rows, 1), nil)
	rows[3].MergeID = 11
	expect(t, Validate(rows, 1), nil)
	view, err := At(rows, 1, "2028-01-01")
	expect(t, err, nil)
	// 合并后仍返回原稳定编号和去向。
	if view[10].Status != "OFF" || view[10].MergeID != 11 {
		t.Fatal("合并后原组织不应丢失")
	}
	checkMergeTarget(t, rows)
}

// checkMergeTarget 对同一笔合并分别验证目标及来源上的禁止条件。
func checkMergeTarget(t *testing.T, rows []Node) {
	t.Helper()
	// 两个品牌交错排列，核对停用对象确为 10 号店的合并目标。
	target := &rows[5]
	if target.ID != rows[3].MergeID {
		t.Fatal("合并测试须停用目标店")
	}
	target.Status = "OFF"
	expect(t, Validate(rows, 1), ErrConflict)
	target.Status = "ON"
	rows[3].MergeID = 10
	// 自指、缺失目标和启用中的合并源均无效。
	expect(t, Validate(rows, 1), ErrConflict)
	rows[3].MergeID = 90
	expect(t, Validate(rows, 1), ErrConflict)
	rows[3].Status, rows[3].MergeID = "ON", 11
	expect(t, Validate(rows, 1), ErrConflict)
}

// TestDisable 停用节点不可继续承接活动下级，也不能停用整棵树的唯一根。
func TestDisable(t *testing.T) {
	rows := group()
	rows[1].Status = "OFF"
	expect(t, Validate(rows, 1), ErrConflict)
	rows = group()
	rows[0].Status = "OFF"
	expect(t, Validate(rows[:1], 1), ErrConflict)
	// 预约启用的部门也必须有当日仍有效的父组织。
	rows = group()
	rows[3].Status = "OFF"
	future := unit(40, 10, "DEPARTMENT", "")
	future.From = "2099-12-01"
	expect(t, Validate(append(rows, future), 1), ErrConflict)
}
