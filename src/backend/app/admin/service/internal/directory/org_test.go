// Holo 组织目录按租户、上下级和排序过滤，检验真实 Ent 读写。
package directory

import (
	"context"
	"errors"
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
)

// orgSample 保存本次测试独立的上下文和两个组织编号。
type orgSample struct {
	ctx     context.Context // Ent 系统视图
	db      *ent.Client     // 独立内存库
	root    uint32          // 当前企业根
	child   uint32          // 本企业部门
	foreign uint32          // 其他企业部门
}

// newOrgSample 创建同名但分属两个企业的组织。
func newOrgSample(t *testing.T) orgSample {
	t.Helper()
	ctx, db := dirEntFixture(t)
	// 两家企业可采用相同名称与编码。
	root := db.OrgUnit.Create().SetTenantID(1).SetType("COMPANY").SetPath("/").
		SetCode("HQ").SetName("总公司").SetSortOrder(50).SaveX(ctx)
	child := db.OrgUnit.Create().SetTenantID(1).SetParentID(root.ID).
		SetCode("OPS").SetName("运营部").SetSortOrder(2).SaveX(ctx)
	foreign := db.OrgUnit.Create().SetTenantID(2).SetCode("OPS").SetName("运营部").SaveX(ctx)
	return orgSample{ctx: ctx, db: db, root: root.ID, child: child.ID, foreign: foreign.ID}
}

// TestDirOrgList 验证分页前的授权、排序及根和节点总数。
func TestDirOrgList(t *testing.T) {
	s := newOrgSample(t)
	// 父节点始终先于子节点，分页后总数仍按完整分支计算。
	q := &api.DirectoryQuery{Page: 1, PageSize: 1}
	rows, err := listOrgUnits(s.ctx, s.db, 1, q)
	if err != nil || rows.Total != 2 || rows.RootCount != 1 || len(rows.Items) != 1 || rows.Items[0].Id != s.root {
		t.Fatalf("根计数或分页错误：%v %v", rows, err)
	}
	// 关键字筛选后仅保留本企业的命中部门。
	q.Keyword = "运营"
	rows, err = listOrgUnits(s.ctx, s.db, 1, q)
	if err != nil || rows.Total != 1 || rows.Items[0].Id != s.child || rows.Items[0].ParentId != s.root {
		t.Fatalf("部门被漏查或越界：%v %v", rows, err)
	}
}

// TestDirOrgBranches 在多个层级上验证用户、岗位可共用的分支助手。
func TestDirOrgBranches(t *testing.T) {
	s := newOrgSample(t)
	team := s.db.OrgUnit.Create().SetTenantID(1).SetParentID(s.child).SetName("计划组").SaveX(s.ctx)
	// 选中组织与其下级均须入选。
	ids, err := orgBranchIDs(s.ctx, s.db, 1, s.child)
	if err != nil || len(ids) != 2 || ids[0] != s.child || ids[1] != team.ID {
		t.Fatalf("组织分支不完整：%v %v", ids, err)
	}
	// 其他企业的节点不能用于本企业筛选。
	_, err = orgBranchIDs(s.ctx, s.db, 1, s.foreign)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("跨企业分支应不可见：%v", err)
	}
}

// TestDirOrgFailure 保证查询出错时不返回空成功。
func TestDirOrgFailure(t *testing.T) {
	s := newOrgSample(t)
	ctx, cancel := context.WithCancel(s.ctx)
	cancel()
	// 终止请求模拟查询失败。
	if _, err := listOrgUnits(ctx, s.db, 1, &api.DirectoryQuery{All: true}); err == nil {
		t.Fatal("不可把读失败视作空组织")
	}
}
