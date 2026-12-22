// Holo 岗位目录验证组织关系、编制数、权限隔离及引用完整性。
package directory

import (
	"testing"

	api "go-wind-admin/api/gen/go/identity/service/v1"
)

// positionInput 创建隶属于指定组织的通用岗位。
func positionInput(org uint32) *Operation {
	return &Operation{Codes: []string{"directory:org:read"}, Data: &api.DirectoryItem{
		Name: "区域主管", Code: "MGR", OrgUnitId: org, Type: "MANAGER", Status: "ON",
		Description: "负责运营", Headcount: 4, SortOrder: 10,
	}}
}

// TestDirPositionList 选中上级组织仍能查看下级岗位。
func TestDirPositionList(t *testing.T) {
	s := newOrgSample(t)
	id := s.save(t, savePosition, positionInput(s.child), nil)
	// 两个企业可以使用相同编码。
	s.db.Position.Create().SetTenantID(2).SetName("区域主管").SetCode("MGR").SetOrgUnitID(s.foreign).SaveX(s.ctx)
	q := &api.DirectoryQuery{OrgUnitId: s.root, Keyword: "区域", Status: "ON", Page: 1, PageSize: 10}
	got, err := listPositions(s.ctx, s.db, 1, q)
	if err != nil || got.Total != 1 || len(got.Items) != 1 {
		t.Fatalf("岗位查询错误：%v %v", got, err)
	}
	row := got.Items[0]
	if row.Id != id || row.OrgUnitName != "运营部" || row.Headcount != 4 || row.Type != "MANAGER" {
		t.Fatalf("岗位回读错误：%v", row)
	}
	// 其他企业不可用于查询。
	q.OrgUnitId = s.foreign
	if _, err = listPositions(s.ctx, s.db, 1, q); err != ErrNotFound {
		t.Fatalf("跨企业岗位可见：%v", err)
	}
}

// TestDirPositionUpdate 显式清零编制而保留原有名称、描述和归属。
func TestDirPositionUpdate(t *testing.T) {
	s := newOrgSample(t)
	id := s.save(t, savePosition, positionInput(s.child), nil)
	s.save(t, savePosition, positionInput(s.child), ErrConflict)
	change := &Operation{ID: id, Mask: []string{"headcount", "status"}, Data: &api.DirectoryItem{Status: "OFF"}}
	if s.save(t, savePosition, change, nil) != id {
		t.Fatal("岗位编号发生变化")
	}
	// 使用停用状态筛选带编制信息的岗位。
	rows, err := listPositions(s.ctx, s.db, 1, &api.DirectoryQuery{All: true, Status: "OFF"})
	if err != nil || rows.Total != 1 || len(rows.Items) != 1 {
		t.Fatalf("状态筛选失败：%v %v", rows, err)
	}
	row := rows.Items[0]
	if row.Description != "负责运营" || row.Name != "区域主管" || row.OrgUnitId != s.child || row.Headcount != 0 {
		t.Fatalf("编制未清零或原字段丢失：%v", row)
	}
}

// TestDirPositionRefs 对停用、换组织和跨客户挂接做保护。
func TestDirPositionRefs(t *testing.T) {
	s := newOrgSample(t)
	s.save(t, savePosition, positionInput(s.foreign), ErrNotFound)
	id := s.save(t, savePosition, positionInput(s.child), nil)
	stop := &Operation{ID: s.child, Mask: []string{"status"}, Data: &api.DirectoryItem{Status: "OFF"}}
	s.save(t, saveOrgUnit, stop, ErrInUse)
	// 在用的岗位不能停用或静默改隶。
	s.db.MembershipPosition.Create().SetTenantID(1).SetMembershipID(1).SetPositionID(id).SetStatus("ACTIVE").SaveX(s.ctx)
	stop.ID = id
	s.save(t, savePosition, stop, ErrInUse)
	move := &Operation{ID: id, Codes: []string{"directory:org:read"}, Mask: []string{"orgUnitId"}, Data: &api.DirectoryItem{OrgUnitId: s.root}}
	s.save(t, savePosition, move, ErrInUse)
}

// TestDirOrgMemberRef 仅有成员关联的部门也不允许停用。
func TestDirOrgMemberRef(t *testing.T) {
	s := newOrgSample(t)
	s.db.MembershipOrgUnit.Create().SetTenantID(1).SetMembershipID(1).SetOrgUnitID(s.child).SetStatus("ACTIVE").SaveX(s.ctx)
	stop := &Operation{ID: s.child, Mask: []string{"status"}, Data: &api.DirectoryItem{Status: "OFF"}}
	s.save(t, saveOrgUnit, stop, ErrInUse)
}
