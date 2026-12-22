// 对组织变更按现有及未来已核准任职反向检查。
package per

import (
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"testing"
)

// coverageTree 门店 3 属于经营公司 2，另有经营公司 4。
func coverageTree() OrgPlan {
	p := OrgPlan{Tenant: 1, Root: 1, Zone: "Asia/Shanghai"}
	for _, n := range []orgperiod.Node{{ID: 1, Kind: "GROUP", Name: "集团"}, {ID: 2, ParentID: 1, Kind: "COMPANY", Name: "甲公司"},
		{ID: 3, ParentID: 2, Kind: "STORE", Name: "一店"}, {ID: 4, ParentID: 1, Kind: "COMPANY", Name: "乙公司"}} {
		n.Code, n.From, n.Status, n.Version = n.Name, "2027-01-01", "ON", 1
		p.Nodes = append(p.Nodes, n)
	}
	return p
}

// changedTree 在未来某一天切换门店版本。
func changedTree() OrgPlan {
	p := coverageTree()
	n := p.Nodes[2]
	p.Nodes[2].Until = "2030-05-01"
	n.From, n.ParentID, n.Version = "2030-05-01", 4, 2
	p.Nodes = append(p.Nodes, n)
	return p
}

// TestPERCoverageOrgChange 开放、预约期间变化须阻断，已在变化之前结束的任职不受影响。
func TestPERCoverageOrgChange(t *testing.T) {
	before, after := coverageTree(), changedTree()
	a := coverageAssignment()
	check := func(want bool) {
		t.Helper()
		err := CheckOrgChange(before, after, []orgfacts.Assignment{a})
		if (err == nil) != want {
			t.Fatalf("组织时间线复核结果不符 %v", err)
		}
	}
	check(false)
	// 对比已在变更前结束的任职及之后才入职的预约。
	a.Period.Until = "2030-05-01"
	check(true)
	a.Period = orgfacts.Period{From: "2030-06-01"}
	check(false)
	after.Nodes[4].ParentID, after.Nodes[4].Status = 2, "OFF"
	check(false)
	after.Nodes[4].Status, after.Nodes[4].Name = "ON", "一店新名称"
	check(true)
}
