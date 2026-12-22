// 字段掩码必须保留来自 Holo 的历史空值，避免未提交数据被默认为零或空串。
package directory

import (
	"testing"

	api "go-wind-admin/api/gen/go/identity/service/v1"
)

// TestDirOrgNullFields 只改排序，其他未填字段应保留 NULL。
func TestDirOrgNullFields(t *testing.T) {
	s := newOrgSample(t)
	before := s.db.OrgUnit.GetX(s.ctx, s.child)
	op := &Operation{ID: s.child, Mask: []string{"sortOrder"}, Data: &api.DirectoryItem{SortOrder: 6, Address: "不应生效"}}
	s.save(t, saveOrgUnit, op, nil)
	got := s.db.OrgUnit.GetX(s.ctx, s.child)
	if got.Address != nil || got.Description != nil || got.Path != before.Path || orgValue(got.SortOrder) != 6 {
		t.Fatal("编辑排序会改写未提交的空值或路径")
	}
}

// TestDirPositionNullFields 仅改岗位编制时不填充未设置的描述。
func TestDirPositionNullFields(t *testing.T) {
	s := newOrgSample(t)
	id := s.db.Position.Create().SetTenantID(1).SetCode("CLERK").SetName("职员").SetOrgUnitID(s.child).SaveX(s.ctx).ID
	op := &Operation{ID: id, Mask: []string{"headcount"}, Data: &api.DirectoryItem{Headcount: 2, Description: "不应生效"}}
	s.save(t, savePosition, op, nil)
	got := s.db.Position.GetX(s.ctx, id)
	if got.Description != nil || orgValue(got.Headcount) != 2 {
		t.Fatal("编辑编制会改写未提交的岗位描述")
	}
}
