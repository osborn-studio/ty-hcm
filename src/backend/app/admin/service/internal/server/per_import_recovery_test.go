// 借助受控数据库钩子模拟慢结果和进度提交前的中断。
package server_test

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
	"sync/atomic"
	"testing"
	"time"
)

// interceptReport 只在隔离库内处理报告，源文件登记不受影响。
func interceptReport(f *fixture, intercept func() error) {
	f.db.Client.HcmPerArtifact.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if kind, _ := m.Field("kind"); kind == "REPORT" {
				if err := intercept(); err != nil {
					return nil, err
				}
			}
			return next.Mutate(ctx, m)
		})
	})
}

// importSample 使用合成姓名和来源键。
func importSample() object {
	return importBody([]byte("来源键,来源版本,人员号,姓名\ns1,v1,0007,测试七"), "csv")
}

// TestPERImportCheckSlow 超过普通请求时限的后台任务不会导致客户端重复受理。
func TestPERImportCheckSlow(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := importSession(t)
	done := make(chan struct{})
	interceptReport(f, func() error { time.Sleep(11 * time.Second); close(done); return nil })
	q := importSample()
	start := time.Now()
	accepted := f.call(t, importPath+"upload", q, 200)
	// 计时从真实上传开始。
	if time.Since(start) >= 10*time.Second || accepted["state"] != "RECEIVED" {
		t.Fatal("受理被慢预检阻塞")
	}
	waitForReport(t, done)
	got := importResult(t, f, object{"objectId": "a", "requestId": q["requestId"]})
	if got["state"] != "WAITING" || got["batchId"] != accepted["batchId"] || time.Since(start) < 11*time.Second {
		t.Fatal("超时回查异常")
	}
}

// waitForReport 等待真实服务时限过去，再按原号取件。
func waitForReport(t *testing.T, done chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("后台未完成")
	}
}

// TestPERImportCheckRestart 中断报告提交，租期届满后重新登录回查同一批。
func TestPERImportCheckRestart(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := importSession(t)
	var once atomic.Bool
	interceptReport(f, func() error {
		if !once.Swap(true) {
			return errors.New("模拟报告提交中断")
		}
		// 先验证中断时的持久状态。
		return nil
	})
	q := importSample()
	accepted := f.call(t, importPath+"upload", q, 200)
	expireImport(t, f, &once)
	restartPersonnel(t, f)
	checkRecovery(t, f, q, accepted)
}

// expireImport 只推进隔离样本的租约，确保旧业务结果确实未提交。
func expireImport(t *testing.T, f *fixture, once *atomic.Bool) {
	t.Helper()
	for start := time.Now(); !once.Load() && time.Since(start) < 6*time.Second; {
		time.Sleep(50 * time.Millisecond)
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	b := db.HcmPerBatch.Query().OnlyX(ctx)
	if !once.Load() || b.State != "CHECKING" || db.HcmPerArtifact.Query().CountX(ctx) != 1 {
		t.Fatal("故障没有回滚")
	}
	db.HcmPerBatch.UpdateOneID(b.ID).SetVersion(b.Version + 1).SetLeaseUntil(b.CreatedAt.Add(time.Microsecond)).ExecX(ctx)
}

// checkRecovery 旧请求号、源文件和报告必须保持唯一。
func checkRecovery(t *testing.T, f *fixture, q, accepted object) {
	t.Helper()
	got := importResult(t, f, object{"objectId": "a", "requestId": q["requestId"]})
	if got["state"] != "WAITING" || got["batchId"] != accepted["batchId"] {
		t.Fatal("批号发生变化", got)
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := f.db.Client
	if db.HcmPerBatch.Query().CountX(ctx) != 1 || db.HcmPerArtifact.Query().CountX(ctx) != 2 || db.HcmPerEffect.Query().CountX(ctx) != 0 {
		t.Fatal("重复采用")
	}
}
