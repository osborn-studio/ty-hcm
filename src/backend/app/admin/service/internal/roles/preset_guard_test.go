// 企业预设异常必须在读取和最终提交前中止，不允许猜测修复。
package roles

import (
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestSharedPresetDrift 持有旧预览，期间预设名称被错置，确认和再次初始化均不得覆盖原证据。
func TestSharedPresetDrift(t *testing.T) {
	s, a := enterpriseActor(t)
	c := prepared(t, s, a, enterpriseCreate("薪酬经理", "finance"))
	ctx, db := viewer.NewSystemViewerContext(t.Context()), s.client
	hr := db.Role.Query().Where(role.TenantID(a.TenantID), role.Code("hcm:hr")).OnlyX(ctx)
	db.Role.UpdateOneID(hr.ID).SetName("人事顾问").ExecX(ctx)
	// 名称和编码必须逐一匹配，不能只数四个预设。
	_, err := s.Change(ctx, a, c)
	expect(t, err, ErrConflict)
	_, _, err = s.List(ctx, a, Filter{})
	expect(t, err, ErrConflict)
	expect(t, s.EnsurePresets(ctx, a.TenantID), ErrConflict)
	if *db.Role.GetX(ctx, hr.ID).Name != "人事顾问" {
		t.Fatal("异常预设被静默覆盖")
	}
}

// TestSharedPresetMissing 丢失预设或存在旧目录重名时不允许办理。
func TestSharedPresetMissing(t *testing.T) {
	s, a := enterpriseActor(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), s.client
	employee := db.Role.Query().Where(role.TenantID(a.TenantID), role.Code("hcm:employee")).OnlyX(ctx)
	db.Role.UpdateOneID(employee.ID).SetCode("old_employee").ExecX(ctx)
	_, err := s.Preview(ctx, a, enterpriseCreate("店长", "manager"))
	expect(t, err, ErrConflict)
	// 没有 HR 扩展的 Holo 历史记录也不能占用预设名称。
	db.Role.UpdateOneID(employee.ID).SetCode("hcm:employee").ExecX(ctx)
	db.Role.Create().SetTenantID(a.TenantID).SetCode("legacy").SetName("hR专 员").ExecX(ctx)
	_, _, err = s.List(ctx, a, Filter{})
	expect(t, err, ErrConflict)
}
