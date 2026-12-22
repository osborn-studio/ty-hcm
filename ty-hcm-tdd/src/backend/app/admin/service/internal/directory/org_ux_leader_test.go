// 组织版本只按当日责任人标识取名，不读取当前节点的负责人。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	wire "go-wind-admin/api/gen/go/identity/service/v1"
	"testing"
)

// TestOrgUXLeaderNames 同一人可在多个历史节点负责，缺失用户及跨企业不回填。
func TestOrgUXLeaderNames(t *testing.T) {
	s := newOrgSample(t)
	first := s.db.User.Create().SetTenantID(1).SetUsername("past").SetRealname("前任").SaveX(s.ctx)
	other := s.db.User.Create().SetTenantID(2).SetUsername("elsewhere").SetRealname("其他企业").SaveX(s.ctx)
	rows := []*api.OrgSnapshot{
		{Node: &wire.DirectoryItem{LeaderId: first.ID}},
		{Node: &wire.DirectoryItem{LeaderId: other.ID}},
		{Node: &wire.DirectoryItem{}},
	}
	if err := snapshotLeaders(s.ctx, s.db, 1, rows); err != nil {
		t.Fatal(err)
	}
	if rows[0].Node.LeaderName != "前任" || rows[1].Node.LeaderName != "" || rows[2].Node.LeaderName != "" {
		t.Fatal("未按当期稳定编号和企业取名")
	}
}
