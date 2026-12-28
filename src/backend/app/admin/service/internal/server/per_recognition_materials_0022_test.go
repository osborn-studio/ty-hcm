// 后台识别在企业缺任一种用途密钥时不领取、不解密、不送识别，报警后任务留待补齐再办。
package server_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// materialsItems22 识别依次用到的五种用途：照片、比对录入值（证件号、姓名、银行卡）和识别结果。
var materialsItems22 = []string{"ASSET", "ID", "NAME", "CARD", "READING"}

// materialsAlarm22 用途密钥不齐的固定报警分类，后接企业号，不含密钥或资料。
const materialsAlarm22 = "PER_RECOGNITION_MATERIALS_MISSING tenant=1"

// TestPER0022BackgroundMaterialsMissing 缺任一种识别用途密钥时一轮零副作用并报警，补齐后下一轮照常识别七项。
func TestPER0022BackgroundMaterialsMissing(t *testing.T) {
	for _, missing := range materialsItems22 {
		t.Run(missing, func(t *testing.T) { checkBackgroundMaterials22(t, missing) })
	}
}

// checkBackgroundMaterials22 只去掉一种用途密钥，其余密钥、守卫和原单保持原样。
func checkBackgroundMaterials22(t *testing.T, missing string) {
	t.Helper()
	v := formalEntry22(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	sock := startSyntheticRecognition22(t, normalReplies22())
	cfg := service.PaddleOCR(sock.dir, true)
	// 当前装配在缺一种用途的密钥簿和完整密钥簿之间切换，数据库和守卫不变。
	full := v.store
	partial := full
	partial.Keys = materialsBook22(t, v.keyRows, missing)
	current := partial
	platform := v.platform
	platform.Materials = func(int64) data.SecretRepo { return current }
	worker := service.NewRecognitionWorker(v.db.Client, platform.Materials, cfg, time.Minute)
	logs, restoreLog := captureLogs22()
	n := mustRound22(t, worker, ctx)
	restoreLog()
	assertMaterialsSkipped22(t, materialsSkipped22{v: v, ctx: ctx, sock: sock, n: n, logs: logs.String(), missing: missing})
	// 任务仍在待处理，密钥补齐后下一轮照常识别七项。
	current = full
	require.Equal(t, len(allPhotoFields22()), mustRound22(t, worker, ctx))
	assertDoneRows22(t, v, ctx)
}

// materialsSkipped22 保存一轮被密钥拦下后的可观察结果。
type materialsSkipped22 struct {
	v       *intake0035             // 真实原单
	ctx     context.Context         // 系统视图上下文
	sock    *syntheticRecognition22 // 合成本机端点
	n       int                     // 本轮成功数
	logs    string                  // 本轮标准日志
	missing string                  // 被去掉的用途
}

// assertMaterialsSkipped22 缺任一种用途时不领取、不解密、不送识别，同一企业每轮只报一次固定分类。
func assertMaterialsSkipped22(t *testing.T, s materialsSkipped22) {
	t.Helper()
	require.Zero(t, s.n)
	require.Zero(t, s.v.db.Client.HcmPerRecognition.Query().CountX(s.ctx), "缺 %s 仍领取了任务", s.missing)
	require.Zero(t, s.v.db.Client.HcmPerViewLog.Query().CountX(s.ctx), "缺 %s 仍读取了照片", s.missing)
	require.Zero(t, s.v.db.Client.HcmPerReview.Query().CountX(s.ctx), "缺 %s 仍形成了人工结论", s.missing)
	require.Zero(t, s.sock.conns.Load(), "缺 %s 仍送识别", s.missing)
	require.Equal(t, 1, strings.Count(s.logs, materialsAlarm22), "同一家企业一轮应只报一次警")
	requireNoSecrets22(t, s.logs)
}

// materialsBook22 从同一组登记行派生密钥簿，只去掉指定用途，其余密钥保持不变。
func materialsBook22(t *testing.T, rows []data.SecretKey, missing string) *data.SecretKeys {
	t.Helper()
	kept := make([]data.SecretKey, 0, len(rows))
	for _, row := range rows {
		if row.Item != missing {
			kept = append(kept, row)
		}
	}
	keys, err := data.NewSecretKeys(kept)
	ensure(t, err)
	return keys
}

// repoGateEnv22 保存完整与缺 READING 的两个后台仓储、原单、端点和密钥齐全时领取的租约。
type repoGateEnv22 struct {
	v       *intake0035              // 真实原单
	ctx     context.Context          // 系统视图上下文
	sock    *syntheticRecognition22  // 合成本机端点
	cfg     service.LocalRecognition // 本机识别配置
	full    data.RecognitionRepo     // 密钥齐全的后台仓储
	partial data.RecognitionRepo     // 缺识别结果用途的后台仓储
	lease   per.PhotoLease           // 密钥齐全时领取的姓名项租约
}

// TestPER0022BackgroundMaterialsRepoGate 后台仓储在领取和取图前自行核对用途密钥，补齐前领取的租约也不能取图。
func TestPER0022BackgroundMaterialsRepoGate(t *testing.T) {
	g := repoGate22(t)
	// 缺识别结果用途时证件类型项不得领取，已领取的租约也不得取图。
	_, err := g.partial.Claim(g.ctx, currentJob22(t, g.v.d, per.IDType, g.cfg.Version))
	require.Error(t, err, "缺识别结果用途仍领取了任务")
	raw, err := g.partial.Photo(g.ctx, g.lease)
	clear(raw)
	require.Error(t, err, "缺识别结果用途仍解密了照片")
	// 只留下密钥齐全时领取的一项，没有任何查看记录和识别连接。
	require.Equal(t, 1, g.v.db.Client.HcmPerRecognition.Query().CountX(g.ctx))
	require.Zero(t, g.v.db.Client.HcmPerViewLog.Query().CountX(g.ctx))
	require.Zero(t, g.sock.conns.Load())
	// 补齐后同一租约可以取图，说明此前拒绝只因用途密钥不齐。
	raw, err = g.full.Photo(g.ctx, g.lease)
	ensure(t, err)
	clear(raw)
	require.Equal(t, 1, g.v.db.Client.HcmPerViewLog.Query().CountX(g.ctx))
}

// TestPER0022BackgroundMaterialsFinishGate 取图后缺钥必须在比对原值和回写之前停止。
func TestPER0022BackgroundMaterialsFinishGate(t *testing.T) {
	g := repoGate22(t)
	// 完整取图后只监听比对密文读取。
	raw, err := g.full.Photo(g.ctx, g.lease)
	ensure(t, err)
	clear(raw)
	var comparisons atomic.Int32
	g.v.db.Client.HcmPerSecret.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			comparisons.Add(1)
			return next.Query(ctx, q)
		})
	}))
	// 缺结果用途时不得进入比对，租约保持处理中。
	_, err = g.partial.Finish(g.ctx, g.lease, per.Observation{Text: "合成姓名"})
	require.Error(t, err)
	require.Zero(t, comparisons.Load(), "缺识别结果用途仍读取比对密文")
	row := g.v.db.Client.HcmPerRecognition.GetX(g.ctx, g.lease.ID)
	require.Equal(t, "PROCESSING", row.State)
	require.Nil(t, row.ResultSecretID)
	require.Equal(t, 1, g.v.db.Client.HcmPerViewLog.Query().CountX(g.ctx))
}

// repoGate22 密钥齐全时先领取姓名项，再去掉识别结果用途派生另一个后台仓储。
func repoGate22(t *testing.T) repoGateEnv22 {
	t.Helper()
	v := formalEntry22(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	sock := startSyntheticRecognition22(t, normalReplies22())
	cfg := service.PaddleOCR(sock.dir, true)
	guard := directory.BackgroundRecognitionGuard(v.db.Client, cfg.Version)
	full := data.BackgroundRecognition(v.store, cfg.Version, time.Minute, guard)
	// 密钥齐全时先领取姓名项，模拟领取之后用途密钥才被撤走。
	lease, err := full.Claim(ctx, currentJob22(t, v.d, per.IDName, cfg.Version))
	ensure(t, err)
	store := v.store
	store.Keys = materialsBook22(t, v.keyRows, "READING")
	partial := data.BackgroundRecognition(store, cfg.Version, time.Minute, guard)
	return repoGateEnv22{v: v, ctx: ctx, sock: sock, cfg: cfg, full: full, partial: partial, lease: lease}
}
