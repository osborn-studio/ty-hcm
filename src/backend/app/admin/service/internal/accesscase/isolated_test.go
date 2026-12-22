package accesscase

import (
	"testing"
)

// TestPayrollSeparation 逐个核准隔离案例的最小授权，改变单个条件后不可继续办理。
func TestPayrollSeparation(t *testing.T) {
	t.Run("试算不能送审", func(t *testing.T) {
		c, in := sampleOperation(t, "calculate", "calculate")
		c.Flow, c.Node = "submit", "payroll"
		if c.Decide(in).Allowed {
			t.Fatal("试算推导出送审")
		}
	})
	t.Run("汇总不能看明细", func(t *testing.T) {
		c, in := sampleOperation(t, "summary", "aggregate")
		c.Fields["wage"] = []string{"raw"}
		if c.Decide(in).Allowed {
			t.Fatal("汇总推导出明细")
		}
	})
	t.Run("尾号不能改原值", func(t *testing.T) {
		c, in := sampleOperation(t, "edit", "masked")
		c.Fields["wage"] = []string{"write"}
		if c.Decide(in).Allowed {
			t.Fatal("尾号推导出原值编辑")
		}
	})
}

// sampleOperation 先用相同身份、工资组、门店和状态验证正例，再分别核实不可借用的权限。
func sampleOperation(t *testing.T, action, use string) (Case, Input) {
	t.Helper()
	c, in := example()
	item := &in.Catalog.Items[0]
	item.ID, item.Action = "pay."+action, action
	in.Rows[0].ItemID, c.ItemID = item.ID, item.ID
	c.Flow, c.Node, item.Profile.Flow, item.Profile.Node = "", "", "", ""
	c.Fields["wage"] = []string{use}
	item.Profile.Fields["wage"] = []string{use}
	if !c.Decide(in).Allowed {
		t.Fatal("核准的独立能力不能执行", action)
	}
	return c, in
}
