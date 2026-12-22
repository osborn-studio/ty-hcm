// 验证账套分配和平台角色关系的静态冲突，不以两份相同的错误记录判定迁移成功。
package reconcile

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
)

// TestProjectionConflict 预约分配失去汇总关联时，原基线已冲突也不得放行。
func TestProjectionConflict(t *testing.T) {
	f := sample(t)
	before := f.capture(t)
	if len(Compare(before, before).Conflicts) != 0 {
		t.Fatal("有效或预约关系被误报")
	}
	// 保留分配与范围，只取消对应的角色投影，模拟存量数据失配。
	f.db.Client.MembershipRole.Update().Where(membershiprole.RoleID(f.response.ID)).SetStatus("DISABLED").ExecX(f.ctx)
	broken := f.capture(t)
	report := Compare(broken, broken)
	if len(report.Conflicts) != 1 || report.Conflicts[0].Table != "hcm_assignment" || report.CanRestore() || report.CanSwitch() {
		t.Fatal("同一套错误数据被放行", report)
	}
}
