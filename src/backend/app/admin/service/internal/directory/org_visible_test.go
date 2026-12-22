// 只读页面按业务日和当前可见范围求交，不回传隐藏组织标识。
package directory

import (
	"go-wind-admin/app/admin/service/internal/orgperiod"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"maps"
	"testing"
)

// TestOrgUXTreeReadRedact 无权根、负责人、合并目标和原路径均不能被还原。
func TestOrgUXTreeReadRedact(t *testing.T) {
	view := map[uint32]orgperiod.Node{
		1: {ID: 1, Name: "总部", Status: "ON"},
		2: {ID: 2, ParentID: 1, Name: "滨江店", Status: "ON", LeaderID: 17, MergeID: 3, Brand: "pine"},
		3: {ID: 3, ParentID: 1, Name: "西湖店", Status: "ON"},
		4: {ID: 4, ParentID: 2, Name: "前厅部", Status: "ON"},
		5: {ID: 5, ParentID: 3, Name: "前厅部", Status: "ON"},
	}
	rows := visibleSnapshots(view, map[uint32]bool{2: true, 4: true}, false)
	if len(rows) != 2 || rows[0].Node.Id != 2 || rows[0].Node.ParentId != 0 || rows[0].Node.LeaderId != 0 || rows[0].MergeId != 0 || rows[0].Brand != "" {
		t.Fatalf("隐藏范围泄露 %v", rows)
	}
	if rows[1].PathName != "滨江店 / 前厅部" || rows[1].Node.ParentId != 2 {
		t.Fatalf("同名部门错误 %v", rows)
	}
	if view[2].ParentID != 1 || view[2].LeaderID != 17 {
		t.Fatal("裁剪污染原始主数据")
	}
	if len(visibleSnapshots(view, nil, false)) != 0 {
		t.Fatal("空授权不得获取整树")
	}
}

// TestOrgUXTreeReadScope 仅本人和审批、其他门店的范围都不能用于读取本门店。
func TestOrgUXTreeReadScope(t *testing.T) {
	view := map[uint32]orgperiod.Node{4: {ID: 4, Kind: "STORE", Status: "ON"}, 5: {ID: 5, Kind: "STORE", Status: "ON"}}
	rows := []scopeproof.Row{
		{ItemID: "audit", Kind: "STORE", Key: "4"}, {ItemID: "read", Kind: "SELF", Key: "SELF"},
		{ItemID: "read", Kind: "STORE", Key: "5"},
	}
	actions := map[string]string{"read": "read", "audit": "audit"}
	allowed := visibleGrants(view, rows, actions)
	if allowed[4] || !allowed[5] || len(allowed) != 1 {
		t.Fatal("错误合并审计和目录阅读权限")
	}
}

// TestOrgUXTreeReadHistory 观察日分别命中原分支与新分支，同名节点不按名称归并。
func TestOrgUXTreeReadHistory(t *testing.T) {
	before := map[uint32]orgperiod.Node{1: {ID: 1, Name: "集团"}, 2: {ID: 2, ParentID: 1, Name: "云松"}, 3: {ID: 3, ParentID: 1, Name: "云溪"}, 4: {ID: 4, Name: "滨江", ParentID: 2, LeaderID: 6}}
	after := maps.Clone(before)
	after[4] = orgperiod.Node{ID: 4, Name: "滨江", ParentID: 3, Status: "OFF", LeaderID: 8}
	for _, c := range []struct {
		view   map[uint32]orgperiod.Node
		path   string
		leader uint32
	}{{before, "集团 / 云松 / 滨江", 6}, {after, "集团 / 云溪 / 滨江", 8}} {
		rows := visibleSnapshots(c.view, map[uint32]bool{1: true, 2: true, 3: true, 4: true}, true)
		if rows[3].PathName != c.path || rows[3].Node.LeaderId != c.leader || rows[3].Node.Id != 4 {
			t.Fatal("误用了其他时段路径或负责人")
		}
	}
}
