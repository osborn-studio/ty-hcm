// 同日父子调整需使用核准终态重算路径，跨日积压不能依次公开过期状态。
package orgactivation_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
)

// current 在原 Holo 树准备一条已应用的部门版本。
func (f *fixture) current(parent uint32, name string) *ent.OrgUnit {
	unit := f.db.OrgUnit.Create().SetTenantID(f.q.TenantID).SetParentID(parent).SetName(name).
		SetDescription("原始附加资料").SetStatus("ON").SaveX(f.ctx)
	f.revision(unit.ID, parent, -2).SetName(name).SetAppliedAt(f.q.At.Add(-time.Hour)).ExecX(f.ctx)
	return unit
}

// closeVersion 仅关闭当前未截止的任职组织段。
func (f *fixture) closeVersion(id uint32, offset int) {
	f.db.HcmOrgVersion.Update().Where(hcmorgversion.OrgID(int64(id)), hcmorgversion.ValidUntilIsNil()).
		SetValidUntil(f.day(offset)).ExecX(f.ctx)
}

// TestMove 跨日只投影最后一期，直接节点和路径变化的下级分别获得审计版本。
func TestMove(t *testing.T) {
	f := setup(t)
	parent := f.current(f.q.Root, "新上级")
	source := f.current(f.q.Root, "原部门")
	child := f.current(source.ID, "下级")
	f.closeVersion(source.ID, -1)
	f.revision(source.ID, f.q.Root, -1).SetName("过期预约").SetValidUntil(f.day(0)).ExecX(f.ctx)
	f.revision(source.ID, parent.ID, 0).SetName("今日部门").ExecX(f.ctx)
	// 同一单位两笔到期审批不能重复修改或重复推进企业版本。
	result, err := f.apply(f.q)
	expect(t, err, nil)
	if result.Applied != 2 || !slices.Equal(result.Changed, []uint32{source.ID, child.ID}) {
		t.Fatal("处理版本数或涉及节点错误")
	}
	f.moved(parent.ID, source.ID, child.ID)
	f.auditCount(2, 1)
}

// moved 验证最新路径已经传递至下级，旧 Holo 附加信息未被覆盖。
func (f *fixture) moved(parent, source, child uint32) {
	f.t.Helper()
	unit := f.db.OrgUnit.GetX(f.ctx, source)
	sub := f.db.OrgUnit.GetX(f.ctx, child)
	path := fmt.Sprintf("/%d/%d/", parent, source)
	if unit.Path == nil || *unit.Path != path || unit.ParentID == nil || *unit.ParentID != parent || *unit.Name != "今日部门" {
		f.t.Fatal("改隶未替换节点及路径")
	}
	if sub.Path == nil || *sub.Path != fmt.Sprintf("%s%d/", path, child) || *sub.Name != "下级" || *sub.Description != "原始附加资料" {
		f.t.Fatal("下级路径或原资料错误")
	}
	// 旧历史不可改名，也不可残留未应用的到期版本。
	prev := f.db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(int64(source)),
		hcmorgversion.ValidFrom(f.day(-1))).OnlyX(f.ctx)
	if prev.Name != "过期预约" || prev.AppliedAt == nil {
		f.t.Fatal("过期审批投影破坏历史")
	}
}
