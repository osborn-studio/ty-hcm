// 组织保存使用真实事务，验证 Holo 稳定编号和引用保护。
package directory

import (
	"context"
	"errors"
	"fmt"
	"testing"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// directoryTestWriter 接受组织或岗位保存动作。
type directoryTestWriter func(context.Context, *ent.Tx, *Operation) (uint32, error)

// save 调用目录保存并核对错误约定，失败时回滚。
func (s orgSample) save(t *testing.T, write directoryTestWriter, op *Operation, want error) uint32 {
	t.Helper()
	tx, err := s.db.Tx(s.ctx)
	if err != nil {
		t.Fatal(err)
	}
	op.TenantID = 1
	op.ActorID = 9
	id, err := write(s.ctx, tx, op)
	orgTestFinish(t, tx, err)
	if !errors.Is(err, want) || (want == nil && id == 0) {
		t.Fatalf("保存结果 id=%d err=%v，预期 %v", id, err, want)
	}
	return id
}

// orgTestFinish 确认验证失败不影响后续断言。
func orgTestFinish(t *testing.T, tx *ent.Tx, err error) {
	t.Helper()
	if err != nil {
		if rb := tx.Rollback(); rb != nil {
			t.Fatal(rb)
		}
	} else if commitErr := tx.Commit(); commitErr != nil {
		t.Fatal(commitErr)
	}
}

// orgInput 创建测试样本，指定已核准企业内的上级。
func orgInput(name, code string, parent uint32) *Operation {
	return &Operation{Data: &api.DirectoryItem{
		Name: name, Code: code, ParentId: parent, Type: "DEPARTMENT", Status: "ON",
		Description: "普通组织", SortOrder: 7,
	}}
}

// TestDirOrgCreate 保存并按掩码更新，同步负责人及保留未传属性。
func TestDirOrgCreate(t *testing.T) {
	s := newOrgSample(t)
	lead := s.db.User.Create().SetTenantID(1).SetUsername("orglead").SetRealname("王主管").SetStatus("NORMAL").SaveX(s.ctx)
	// 仅改负责人和排序，名称和类型须保留。
	id := s.save(t, saveOrgUnit, orgInput("技术部", "TECH", s.root), nil)
	change := &Operation{ID: id, Codes: []string{"directory:user:read"}, Mask: []string{"leaderId", "sortOrder"}, Data: &api.DirectoryItem{LeaderId: lead.ID, SortOrder: 1}}
	if s.save(t, saveOrgUnit, change, nil) != id {
		t.Fatal("组织主键变化")
	}
	got, err := listOrgUnits(s.ctx, s.db, 1, &api.DirectoryQuery{OrgUnitId: id, All: true})
	if err != nil || got.Total != 1 || len(got.Items) != 1 {
		t.Fatalf("回读失败：%v %v", got, err)
	}
	// 负责人从已授权的账号中批量补全。
	row := got.Items[0]
	if row.Name != "技术部" || row.Code != "TECH" || row.Description != "普通组织" || row.SortOrder != 1 || row.LeaderName != "王主管" {
		t.Fatalf("未传字段或负责人不正确：%v", row)
	}
}

// TestDirOrgConflict 同级重名、同企业重码、越界挂接和循环均无效。
func TestDirOrgConflict(t *testing.T) {
	s := newOrgSample(t)
	s.save(t, saveOrgUnit, orgInput("运营部", "X", s.root), ErrConflict)
	s.save(t, saveOrgUnit, orgInput("采购", "OPS", s.root), ErrConflict)
	s.save(t, saveOrgUnit, orgInput("采购", "X", s.foreign), ErrNotFound)
	// 禁止把父节点移动到自己的下级。
	move := &Operation{ID: s.root, Mask: []string{"parentId"}, Data: &api.DirectoryItem{ParentId: s.child}}
	s.save(t, saveOrgUnit, move, ErrInvalid)
	// 其他企业负责人与组织不可引用。
	other := s.db.User.Create().SetTenantID(2).SetUsername("otherlead").SetStatus("NORMAL").SaveX(s.ctx)
	bad := orgInput("采购", "X", s.root)
	bad.Codes = []string{"directory:user:read"}
	bad.Data.LeaderId = other.ID
	s.save(t, saveOrgUnit, bad, ErrNotFound)
	move.ID = s.foreign
	s.save(t, saveOrgUnit, move, ErrNotFound)
}

// TestDirOrgMove 迁移多层组织，下级路径必须与上级一致。
func TestDirOrgMove(t *testing.T) {
	s := newOrgSample(t)
	node := s.save(t, saveOrgUnit, orgInput("采购", "BUY", s.root), nil)
	nested := s.save(t, saveOrgUnit, orgInput("供应", "SUP", node), nil)
	target := s.save(t, saveOrgUnit, orgInput("大区", "AREA", s.root), nil)
	// 采用 Holo 根为斜线的路径规则。
	move := &Operation{ID: node, Mask: []string{"parentId"}, Data: &api.DirectoryItem{ParentId: target}}
	s.save(t, saveOrgUnit, move, nil)
	row := s.db.OrgUnit.GetX(s.ctx, nested)
	want := fmt.Sprintf("/%d/%d/%d/", target, node, nested)
	if row.Path == nil || *row.Path != want {
		t.Fatalf("下级路径 %v，预期 %s", row.Path, want)
	}
}

// TestDirOrgDisable 停用保护有效下级，已停用父节点不能再挂新组织。
func TestDirOrgDisable(t *testing.T) {
	s := newOrgSample(t)
	stop := &Operation{ID: s.root, Mask: []string{"status"}, Data: &api.DirectoryItem{Status: "OFF"}}
	s.save(t, saveOrgUnit, stop, ErrInUse)
	stop.ID = s.child
	s.save(t, saveOrgUnit, stop, nil)
	// 停用后仍可查历史关联。
	rows, err := listOrgUnits(s.ctx, s.db, 1, &api.DirectoryQuery{All: true, Status: "OFF"})
	if err != nil || rows.Total != 1 || rows.Items[0].Id != s.child {
		t.Fatalf("停用状态错误：%v %v", rows, err)
	}
	s.save(t, saveOrgUnit, orgInput("新部门", "NEW", s.child), ErrInvalid)
}
