// P10 在真实 HTTP 回包上验证字段缺席，避免以空值或星号占位。
package server_test

import "testing"

// TestPER0062NameAbsent 已有名册和备注许可，缺少姓名原文资格时三种回执均不得携带姓名。
func TestPER0062NameAbsent(t *testing.T) {
	a, spec := liveRoster(t)
	in := noteInput(t, a, spec["arrivalDate"])
	target := in["target"].(object)
	row := oneRoster(t, rosterQuery(t, a.reader, target["query"].(object)))
	detail := oneRoster(t, a.reader.call(t, rosterPath+"detail", target, 200))
	saved := a.reader.call(t, rosterPath+"note", in, 200)
	// 保存备注后也不得把不可读字段补回。
	for i, v := range []object{row, detail, saved} {
		if _, exists := v["name"]; exists {
			t.Errorf("第 %d 份回包泄露了姓名字段", i)
		}
	}
	if saved["note"] != "交接确认" || saved["version"] != "1" {
		t.Fatal("独立备注回执错误")
	}
}
