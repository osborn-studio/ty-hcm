// 从最终业务变更注入审计故障，确保所有人事写入和回执均已参与回滚。
package server_test

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// failOnboardAudit 在事务末端仅拒绝一次，确认重试能恢复。
func failOnboardAudit(a *approvalEnv) *atomic.Bool {
	var failed atomic.Bool
	a.db.Client.HcmPerChange.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if !failed.Swap(true) {
				return nil, errors.New("模拟入职变更审计失败")
			}
			return next.Mutate(ctx, m)
		})
	})
	return &failed
}

// noOnboard 受阻或失败时只有既有预占、原申请和待核意图。
func noOnboard(t *testing.T, a *approvalEnv) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerPerson.Query().CountX(ctx) != 0 || db.HcmPerEmployment.Query().CountX(ctx) != 0 || db.HcmPerTerm.Query().CountX(ctx) != 0 || db.HcmPerIdentifier.Query().CountX(ctx) != 0 {
		t.Fatal("残留人或雇佣")
	}
	if db.HcmPerSegment.Query().CountX(ctx) != 0 || db.HcmPerBasis.Query().CountX(ctx) != 0 || db.HcmPerChange.Query().CountX(ctx) != 0 || db.HcmPerEffect.Query().CountX(ctx) != 0 {
		t.Fatal("残留任职、变更或生效结果")
	}
	// 已核准待执行的预约必须原样保留。
	if db.HcmPerCounter.Query().OnlyX(ctx).NextValue != 7 || db.HcmPerSeat.Query().OnlyX(ctx).State != "HELD" || db.HcmPerClaim.Query().OnlyX(ctx).State != "OPEN" {
		t.Fatal("错误消耗永久号或占用")
	}
}

// TestPEROnboardAudit 断连后新服务核实原尝试，重放不能再次派发。
func TestPEROnboardAudit(t *testing.T) {
	a := onboardSetup(t)
	spec := onboardFixture(t, a)
	out := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	failed := failOnboardAudit(a)
	q := entryAction(out, "DISPATCH")
	got := approvalConfirm(t, a.reader, q)
	if !failed.Load() || got["execution"] != "CHECKING" {
		t.Fatal("审计故障未回到待核", got["execution"])
	}
	noOnboard(t, a)
	// 重试原号不建人并可核实失败。
	restartPersonnel(t, a.reader)
	a.reader.call(t, approvalPath+"change", q, 200)
	checked := approvalConfirm(t, a.reader, entryAction(got, "CHECK"))
	if checked["execution"] != "BLOCKED" || checked["issue"] != "FLOW_NOT_APPLIED" {
		t.Fatal("未核清原尝试", checked["execution"], checked["issue"])
	}
	noOnboard(t, a)
}

// TestPEROnboardBlocked 批准后仍应核准实际到岗、外部证明、岗位和原始文件。
func TestPEROnboardBlocked(t *testing.T) {
	for _, reason := range []string{"到岗待核", "外部缺证", "岗位停用", "材料缺失", "凭据失效", "成本不平"} {
		t.Run(reason, func(t *testing.T) {
			a := onboardSetup(t)
			spec := onboardFixture(t, a)
			out := executionReady(t, a)
			noOnboard(t, a)
			// 先改变单项事实，再使用原版指令执行。
			invalidateOnboard(t, a, spec, reason)
			authorizeOnboard(t, a, spec)
			got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
			if got["execution"] != "BLOCKED" {
				t.Fatal("不完整资料仍可投递", got["execution"])
			}
			noOnboard(t, a)
		})
	}
}

// invalidateOnboard 每次只改变一个条件，以免多个错误相互掩盖。
func invalidateOnboard(t *testing.T, a *approvalEnv, spec object, reason string) {
	t.Helper()
	switch reason {
	case "到岗待核":
		spec["arrivalState"] = "PENDING"
	case "外部缺证":
		spec["authority"] = "EXTERNAL"
	case "岗位停用":
		a.db.Client.Position.Update().SetStatus("OFF").ExecX(viewer.NewSystemViewerContext(t.Context()))
	case "材料缺失":
		removeEntryMaterial(t)
	case "凭据失效":
		spec["attendance"] = ""
	// 单一中心也必须完整分摊。
	case "成本不平":
		spec["ratio"] = "0.8"
	}
}

// removeEntryMaterial 仅移动当前合成测试的临时上传目录。
func removeEntryMaterial(t *testing.T) {
	t.Helper()
	root := os.Getenv("PLAT_PER_MATERIAL_DIR")
	if root == "" {
		t.Fatal("缺测试材料目录")
	}
	ensure(t, os.Rename(root, filepath.Join(filepath.Dir(root), "removed")))
}
