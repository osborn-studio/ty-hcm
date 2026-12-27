// 资料矩阵的硬下限在存储层同样生效：绕过保存接口直接写入的关闭审批必看照片不被读取，也不能据此办理。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0013MandatoryStored 直接写入关闭审批必看照片的矩阵时，系统拒绝读取和办理，不当作允许，也不当作单纯失权。
func TestPER0013MandatoryStored(t *testing.T) {
	a := approvalAt(t, originalCatalog0015, "4001")
	agent := a.approvalAgent(t, "recover", "exception_return")
	out, d := submitEntry0015(t, a)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	task := db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).OnlyX(ctx)
	// 保存接口不允许的设置只能绕过接口直接落库。
	m := matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}
	m.fields["approvalView"]["identity.photo"] = "none"
	m.save(t, a)
	// 读取：不合法的现行版整体拒绝，不回落到初始值或上一版。
	if _, err := perstore.LoadFieldVersions(ctx, db, 1, []string{"co1"}); err == nil {
		t.Fatal("关闭审批必看照片的资料版被读取")
	}
	// 办理：同意、退回和受阻处置都不得借这份设置继续，也不是仅失权的 403。
	a.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 409)
	back := approvalAction(out, "RETURN")
	back["reason"] = "合成退回原因"
	a.checker.call(t, approvalPath+"preview", back, 409)
	agent.call(t, approvalPath+"preview", approvalAction(out, "SUSPEND"), 409)
	current := db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).OnlyX(ctx)
	if current.State != task.State || current.Generation != task.Generation || db.HcmPerSeat.Query().Where(hcmperseat.RevisionID(d.RevisionID)).OnlyX(ctx).State != "HELD" {
		t.Fatal("被拒绝的读取或办理改动了任务或预留")
	}
}
