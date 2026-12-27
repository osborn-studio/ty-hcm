// 后台识别在撤权、停用、删除和换绑后不得领取任务、读取照片或写回结果。
package server_test

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/per/envelope"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0022BackgroundPermissionRecheck 经办资格或照片字段授权回收后不再产生识别记录。
func TestPER0022BackgroundPermissionRecheck(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(t *testing.T, v *intake0035)
	}{
		{"user-disabled", disableOwner22},
		{"user-deleted", deleteOwner22},
		{"binding-ended", endOwnerBinding22},
		{"field-revoked", revokePhotoField22},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkBackgroundDenied22(t, formalEntry22(t), tc.mutate)
		})
	}
}

// checkBackgroundDenied22 一轮后台识别必须不建任务、不写查看记录且不连接识别端点。
func checkBackgroundDenied22(t *testing.T, v *intake0035, mutate func(t *testing.T, v *intake0035)) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	mutate(t, v)
	sock := startSyntheticRecognition22(t, normalReplies22())
	cfg := service.PaddleOCR(sock.dir, true)
	worker := service.NewRecognitionWorker(v.db.Client, v.platform.Materials, cfg, time.Minute)
	require.Zero(t, mustRound22(t, worker, ctx))
	require.Zero(t, v.db.Client.HcmPerRecognition.Query().CountX(ctx))
	require.Zero(t, v.db.Client.HcmPerViewLog.Query().CountX(ctx))
	require.Zero(t, sock.conns.Load())
	require.Zero(t, sock.peak.Load())
}

// ownerBinding22 取当前手续对应真实经办绑定。
func ownerBinding22(t *testing.T, v *intake0035) *ent.HcmPersonBinding {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	doc := v.db.Client.HcmPerDocket.GetX(ctx, v.d.ID)
	return v.db.Client.HcmPersonBinding.GetX(ctx, doc.OwnerBindingID)
}

// disableOwner22 停用当前经办账号。
func disableOwner22(t *testing.T, v *intake0035) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	b := ownerBinding22(t, v)
	v.db.Client.User.UpdateOneID(uint32(b.UserID)).SetStatus("DISABLED").ExecX(ctx)
}

// deleteOwner22 软删除当前经办账号。
func deleteOwner22(t *testing.T, v *intake0035) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	b := ownerBinding22(t, v)
	v.db.Client.User.UpdateOneID(uint32(b.UserID)).SetDeletedAt(time.Now().UTC()).ExecX(ctx)
}

// endOwnerBinding22 结束当前经办绑定。
func endOwnerBinding22(t *testing.T, v *intake0035) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	b := ownerBinding22(t, v)
	v.db.Client.HcmPersonBinding.UpdateOneID(b.ID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
}

// revokePhotoField22 收回经办核验列的照片权限。
func revokePhotoField22(t *testing.T, v *intake0035) {
	t.Helper()
	fields := per.InitialFieldMatrix()
	fields["handle"]["identity.photo"] = "none"
	(matrixRecord12{0, "INDEPENDENT", fields}).save(t, v.approvalEnv)
}

// TestPER0022BackgroundSelfBindingEnded 本人入口换绑结束后该单也不再被后台识别。
func TestPER0022BackgroundSelfBindingEnded(t *testing.T) {
	v := start0035(t)
	sealInPlace22(t, v, v.form0035(t))
	checkBackgroundDenied22(t, v, func(t *testing.T, v *intake0035) {
		ctx := viewer.NewSystemViewerContext(t.Context())
		access := v.db.Client.HcmPerEntryAccess.Query().OnlyX(ctx)
		require.NotNil(t, access.BindingID)
		v.db.Client.HcmPersonBinding.UpdateOneID(*access.BindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	})
}

// TestPER0022FormalAssemblyMaterials 正式 HTTP 装配按材料守卫决定启用，缺守卫时停用且不扫描。
func TestPER0022FormalAssemblyMaterials(t *testing.T) {
	v := formalEntry22(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	sock := startSyntheticRecognition22(t, normalReplies22())
	cfg := service.PaddleOCR(sock.dir, true)
	// 使用正式 NewPersonnelHTTP、真实临时密钥和企业材料目录装配。
	platform := formalMaterialPlatform22(t, v, cfg)
	repo := platform.Materials(1)
	got := platform.RecognitionConfig()
	if formalAssemblyReady22(repo) {
		require.True(t, got.Enabled, "材料守卫与密钥齐全时应正式启用")
	} else {
		require.False(t, got.Enabled, "正式装配缺 Uses 或 Jobs 仍显示启用")
		require.Equal(t, "MANUAL", got.Version)
		requireFormalNoScan22(t, v, formalScan22{platform: platform, cfg: cfg}, ctx)
	}
	// 即使材料装配曾存在，去掉 Uses 或 Jobs 后也必须明确停用且不扫描。
	checkFormalMissing22(t, v, ctx, formalMissing22{cfg: cfg, repo: repo})
}

// formalKeyRow22 与库外正式登记保持同一结构，密钥只存在于本例临时文件。
type formalKeyRow22 struct {
	Item                  string // 合成材料用途
	envelope.EnvelopeKeys        // 随机密钥及校验值
}

// formalKeyFile22 生成临时私有密钥登记，供正式 NewPersonnelHTTP 装配读取。
func formalKeyFile22(t *testing.T, items ...string) string {
	t.Helper()
	rows := make([]formalKeyRow22, 0, len(items))
	// 每个用途使用独立随机密钥与当前企业版本。
	for _, item := range items {
		var k envelope.EnvelopeKeys
		k.Tenant, k.Version = 1, 1
		_, _ = rand.Read(k.SealKey[:])
		_, _ = rand.Read(k.MatchKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		rows = append(rows, formalKeyRow22{Item: item, EnvelopeKeys: k})
	}
	// 与正式库外登记采用同一 JSON 结构，文件只对当前用户可读。
	body, err := json.Marshal(rows)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "synthetic-keys.json")
	require.NoError(t, os.WriteFile(path, body, 0600))
	return path
}

// formalMaterialPlatform22 走正式 HTTP 装配并准备临时材料目录与密钥文件。
func formalMaterialPlatform22(t *testing.T, v *intake0035, cfg service.LocalRecognition) *service.Platform {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	t.Setenv("PLAT_PER_KEYS_FILE", formalKeyFile22(t, "ASSET", "READING", "REASON"))
	platform := service.NewPlatform(nil, nil, nil, service.Management{Recognition: cfg})
	server.NewPersonnelHTTP(platform, v.db.Client, data.InstalledPersonnelKeys())
	return platform
}

// formalAssemblyReady22 核对正式装配是否同时提供企业密钥与 Uses/Jobs 守卫。
func formalAssemblyReady22(repo data.SecretRepo) bool {
	return repo.DB != nil && repo.Keys != nil && repo.Uses.Clock != nil && repo.Uses.Scopes != nil && repo.Jobs.WithParts != nil
}

// formalMissing22 保存去掉材料装配后的配置和基础仓储。
type formalMissing22 struct {
	cfg  service.LocalRecognition // 启动时本机识别配置
	repo data.SecretRepo          // 正式装配返回的仓储
}

// checkFormalMissing22 模拟缺少材料装配时识别必须停用且不写识别或查看记录。
func checkFormalMissing22(t *testing.T, v *intake0035, ctx context.Context, missing formalMissing22) {
	t.Helper()
	repo := missing.repo
	repo.Uses, repo.Jobs = data.UseGuard{}, data.MaterialJobs{}
	platform := service.NewPlatform(nil, nil, nil, service.Management{Recognition: missing.cfg})
	platform.Materials = func(int64) data.SecretRepo { return repo }
	require.False(t, platform.RecognitionConfig().Enabled, "缺 Uses 或 Jobs 仍显示启用")
	requireFormalNoScan22(t, v, formalScan22{platform: platform, cfg: missing.cfg}, ctx)
}

// formalScan22 是正式装配的仓储和本机配置。
type formalScan22 struct {
	platform *service.Platform        // 正式入口装配的平台
	cfg      service.LocalRecognition // 启动时本机识别配置
}

// requireFormalNoScan22 用正式装配的仓储执行一轮后台识别并核对零副作用。
func requireFormalNoScan22(t *testing.T, v *intake0035, s formalScan22, ctx context.Context) {
	t.Helper()
	worker := service.NewRecognitionWorker(v.db.Client, s.platform.Materials, s.cfg, time.Minute)
	require.Zero(t, mustRound22(t, worker, ctx))
	require.Zero(t, v.db.Client.HcmPerRecognition.Query().CountX(ctx))
	require.Zero(t, v.db.Client.HcmPerViewLog.Query().CountX(ctx))
}
