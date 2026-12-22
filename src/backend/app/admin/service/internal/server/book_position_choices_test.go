// 用户岗位候选只显示当前有效项，岗位管理分页保留历史状态语义。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestBookUserPositionChoices 启用但已到期的岗位不出现在用户选项。
func TestBookUserPositionChoices(t *testing.T) {
	f := enterpriseFixture(t)
	db := f.db.Client
	ctx := viewer.NewSystemViewerContext(t.Context())
	a := db.OrgUnit.Query().Where(orgunit.Code("A")).OnlyIDX(ctx)
	db.Position.Create().SetTenantID(1).SetOrgUnitID(a).SetName("已到期").SetCode("END").SetStatus("ON").SetEndAt(time.Now()).ExecX(ctx)
	db.Position.Create().SetTenantID(1).SetOrgUnitID(a).SetName("未开始").SetCode("NEXT").SetStatus("ON").SetStartAt(time.Now().Add(time.Hour)).ExecX(ctx)
	f.call(t, "positions", orgPosition(a), 200)
	// 选择与分页查询同时检查统计，防止后置隐藏。
	if got := f.call(t, "positions?status=ON&all=true", nil, 200); got["total"] != "1" {
		t.Fatal("岗位候选包含时段外的岗位")
	}
	if got := f.call(t, "positions?status=ON&page=1", nil, 200); got["total"] != "3" {
		t.Fatal("岗位页遗漏历史记录")
	}
}
