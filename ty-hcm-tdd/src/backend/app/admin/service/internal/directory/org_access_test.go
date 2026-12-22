// 修改跨目录的关联需要能查看相应候选，其他字段仍可独立编辑。
package directory

import "testing"

// TestDirOrgLeaderAccess 无用户查看资格时，新建可不设负责人，指定或解除负责人均须拒绝。
func TestDirOrgLeaderAccess(t *testing.T) {
	s := newOrgSample(t)
	lead := s.db.User.Create().SetTenantID(1).SetUsername("director").SetStatus("NORMAL").SaveX(s.ctx)
	op := orgInput("品控部", "QA", s.root)
	op.Codes = []string{"directory:org:read", "directory:org:write"}
	op.Data.LeaderId = lead.ID
	s.save(t, saveOrgUnit, op, ErrForbidden)
	op.Data.LeaderId = 0
	op.ID = s.save(t, saveOrgUnit, op, nil)
	// 明确取消负责人同样是一项关联变更。
	op.Mask = []string{"leaderId"}
	s.save(t, saveOrgUnit, op, ErrForbidden)
	op.Data.LeaderId = lead.ID
	s.save(t, saveOrgUnit, op, ErrForbidden)
	op.Mask = []string{"sortOrder"}
	s.save(t, saveOrgUnit, op, nil)
}

// TestDirPositionOrgAccess 无组织查看资格时可以独立编辑编制，但不能新建或变更所属组织。
func TestDirPositionOrgAccess(t *testing.T) {
	s := newOrgSample(t)
	op := positionInput(s.child)
	op.Codes = []string{"directory:position:read", "directory:position:write"}
	s.save(t, savePosition, op, ErrForbidden)
	op.ID = s.save(t, savePosition, positionInput(s.child), nil)
	op.Mask = []string{"orgUnitId"}
	op.Data.OrgUnitId = s.root
	s.save(t, savePosition, op, ErrForbidden)
	// 局部更新不能覆盖原归属。
	op.Mask, op.Data.Headcount = []string{"headcount"}, 8
	s.save(t, savePosition, op, nil)
	row := s.db.Position.GetX(s.ctx, op.ID)
	if orgValue(row.Headcount) != 8 || orgValue(row.OrgUnitID) != s.child {
		t.Fatal("独立调整编制或保留岗位归属失败")
	}
}
