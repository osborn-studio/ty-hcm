// 发单前再次核对原件与本次选组，不能靠登记号一致放行其他安排。
package service

import (
	"testing"
)

// TestPER0059FrozenHire 同一登记选中后替换工资或物理行均不发单。
func TestPER0059FrozenHire(t *testing.T) {
	for _, change := range []func(*hireLine){
		func(v *hireLine) { v.row.Values["工资金额"] = "18.00" },
		func(v *hireLine) { v.row.Line++ },
	} {
		p := previewHires(t, hireSheet(t), checkedHires)
		key := p.Notices()[0].Key
		change(&p.lines[0])
		// 确定未交发单器的原件错误不可标作已提交或结果未知。
		f := &fakeHires{}
		got := confirmHires(t, p, f, key)
		if len(got) != 1 || got[0].State != "FAILED" || got[0].Case != 0 || f.opens != 0 || f.issues != 0 {
			t.Error("选组后替换原件仍发单", got)
		}
	}
}
