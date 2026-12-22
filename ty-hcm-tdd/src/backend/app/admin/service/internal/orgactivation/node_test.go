// 已审批版本与原 Holo 节点的稳定编号及业务日转换。
package orgactivation_test

import (
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestNode 保留日期列原有日历值，不通过 UTC 换算改变所属自然日。
func TestNode(t *testing.T) {
	zone := time.FixedZone("test", 8*3600)
	day := time.Date(2028, 2, 29, 0, 0, 0, 0, zone)
	end := day.AddDate(0, 0, 1)
	parent, leader := int64(3), int64(4)
	raw := &ent.HcmOrgVersion{ID: 5, TenantID: 1, OrgID: 2, ParentID: &parent, LeaderID: &leader, Kind: "STORE",
		Name: "门店", Code: "01", Brand: "brand", Status: "ON", ValidFrom: day, ValidUntil: &end}
	n := orgactivation.Node(raw)
	if n.ID != 2 || n.Version != 5 || n.ParentID != 3 || n.LeaderID != 4 || n.MergeID != 0 || n.Kind != "STORE" || n.Status != "ON" ||
		n.From != "2028-02-29" || n.Until != "2028-03-01" || n.Name != "门店" || n.Code != "01" || n.Brand != "brand" {
		t.Fatal("版本转换错误")
	}
	// 业务分类不干扰原菜单可识别的 Holo 类型。
	if orgactivation.Type("GROUP") != "COMPANY" || orgactivation.Type("STORE") != "DIVISION" || orgactivation.Type("STALL") != "TEAM" || orgactivation.Type("other") != "" {
		t.Fatal("组织类型映射错误")
	}
}
