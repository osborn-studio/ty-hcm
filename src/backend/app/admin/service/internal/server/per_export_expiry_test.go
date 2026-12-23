// 临时名册按二十四小时边界清理，正式工资档案及未到期文件保持完整。
package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	// 底座文件、人事批次和私有材料对象均在真实隔离库中核对。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/file"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// exportExpirySpec 描述一种受控批次及其文件状态。
type exportExpirySpec struct {
	kind       string    // 批次类型
	state      string    // 文件状态
	archiveRef string    // 正式归档引用
	expires    time.Time // 取件截止
}

// exportExpiryEntry 保存同一真实文件的存储及数据库证据。
type exportExpiryEntry struct {
	batch    *ent.HcmPerBatch         // 原受理批次
	file     *ent.File                // 底座文件记录
	artifact *ent.HcmPerArtifact      // 名册文件记录
	material *perstore.MaterialObject // 私有物理对象
}

// exportExpiryFixture 在真实隔离库中提供到期及对照样本。
type exportExpiryFixture struct {
	ctx     context.Context   // 系统 viewer 上下文
	db      *ent.Client       // 真实隔离库客户端
	dir     string            // 本测试私有目录
	book    *ent.HcmBook      // 已核准账套
	owner   uint32            // 当前经办账号
	binding int64             // 当前有效人员绑定
	expires time.Time         // 二十四小时截止
	expired exportExpiryEntry // 到期临时名册
	current exportExpiryEntry // 未到期临时名册
	payroll exportExpiryEntry // 到期正式工资名册
}

// TestPERExportExpiryCleanup 验证截止前一微秒、截止时刻及重复清理。
func TestPERExportExpiryCleanup(t *testing.T) {
	f := newExportExpiryFixture(t)
	f.seed(t)
	// 截止前一微秒不能清理任何对象。
	f.requireCount(t, f.expires.Add(-time.Microsecond), 0)
	f.requireState(t, false)
	// 等于截止时只清理一份临时名册，重复执行不得重复计数。
	f.requireCount(t, f.expires, 1)
	f.requireState(t, true)
	f.requireCount(t, f.expires, 0)
	f.requireState(t, true)
}

// newExportExpiryFixture 复用受控企业、账套、成员和绑定。
func newExportExpiryFixture(t *testing.T) *exportExpiryFixture {
	t.Helper()
	a := approvalAt(t, approvalItems, "4001")
	dir := t.TempDir()
	t.Setenv("PLAT_PER_MATERIAL_DIR", dir)
	ctx := viewer.NewSystemViewerContext(t.Context())
	owner := a.db.Client.User.Query().Where(user.Username(a.reader.login["username"].(string))).OnlyIDX(ctx)
	binding := a.db.Client.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(owner)), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
	created := time.Date(2028, time.March, 1, 2, 3, 4, 5000, time.UTC)
	return &exportExpiryFixture{ctx: ctx, db: a.db.Client, dir: dir, book: a.book, owner: owner, binding: binding.ID, expires: created.Add(24 * time.Hour)}
}

// seed 分别建立到期临时、未到期临时和到期正式名册。
func (f *exportExpiryFixture) seed(t *testing.T) {
	t.Helper()
	f.expired = f.create(t, exportExpirySpec{kind: "EXPORT", state: "READY", expires: f.expires})
	f.current = f.create(t, exportExpirySpec{kind: "EXPORT", state: "READY", expires: f.expires.Add(time.Hour)})
	f.payroll = f.create(t, exportExpirySpec{kind: "PAYROLL", state: "ISSUED", archiveRef: "archive-payroll-expiry", expires: f.expires})
}

// create 暂存真实私有文件并建立完整受理链。
func (f *exportExpiryFixture) create(t *testing.T, spec exportExpirySpec) exportExpiryEntry {
	t.Helper()
	material, err := perstore.StageImport("xlsx", []byte("PK\x03\x04"+spec.kind+spec.state))
	ensure(t, err)
	command := f.createCommand(t, spec.kind, material.Key)
	batch := f.createBatch(t, command, spec)
	stored := f.createFile(t, material)
	item := exportExpiryEntry{batch: batch, file: stored, material: material}
	item.artifact = f.createArtifact(t, item, spec)
	return item
}

// createCommand 写入与当前企业和账套一致且按对象区分的真实受理命令。
func (f *exportExpiryFixture) createCommand(t *testing.T, kind, key string) *ent.HcmCommand {
	t.Helper()
	return f.db.HcmCommand.Create().SetTenantID(f.book.TenantID).SetBookID(f.book.ID).
		SetActorKey("export-expiry").SetActionCode("PER_" + kind).SetObjectKey("expiry-roster-" + key).
		SetRequestKey("expiry-" + kind + "-" + key).SetRequestDigest(strings.Repeat("a", 64)).SetTraceID("trace-expiry-" + key).
		SetOutcome("COMPLETED").SetResultRef("batch:" + kind).SaveX(f.ctx)
}

// createBatch 保留完成批次的冻结摘要及二十四小时有效期。
func (f *exportExpiryFixture) createBatch(t *testing.T, command *ent.HcmCommand, spec exportExpirySpec) *ent.HcmPerBatch {
	t.Helper()
	created := spec.expires.Add(-24 * time.Hour)
	return f.db.HcmPerBatch.Create().SetTenantID(f.book.TenantID).SetBookID(f.book.ID).SetKind(spec.kind).
		SetOwnerID(int64(f.owner)).SetBindingID(f.binding).SetCommandID(command.ID).SetScopeDigest(strings.Repeat("b", 64)).
		SetSnapshotVersion(1).SetCriteria([]byte(`{"version":1}`)).SetDigest(strings.Repeat("c", 64)).
		SetState("COMPLETED").SetCreatedAt(created).SetFinishedAt(created).SetExpiresAt(spec.expires).SaveX(f.ctx)
}

// createFile 用底座文件记录关联真实暂存对象。
func (f *exportExpiryFixture) createFile(t *testing.T, material *perstore.MaterialObject) *ent.File {
	t.Helper()
	return f.db.File.Create().SetTenantID(uint32(f.book.TenantID)).SetCreatedBy(f.owner).SetProvider(file.ProviderLocal).
		SetFileGUID(material.Key).SetContentHash(material.Digest).SetSize(material.Size).SetExtension(material.Extension).SaveX(f.ctx)
}

// createArtifact 登记名册摘要、截止时刻和可选正式归档引用。
func (f *exportExpiryFixture) createArtifact(t *testing.T, item exportExpiryEntry, spec exportExpirySpec) *ent.HcmPerArtifact {
	t.Helper()
	builder := f.db.HcmPerArtifact.Create().SetTenantID(item.batch.TenantID).SetBookID(item.batch.BookID).SetBatchID(item.batch.ID).
		SetKind("ROSTER").SetFileID(int64(item.file.ID)).SetFileVersion(item.material.Version).SetDigest(item.material.Digest).
		SetManifest([]byte(`{"version":1,"count":1}`)).SetState(spec.state).SetExpiresAt(spec.expires)
	// 只有正式签发工资名册携带归档引用。
	if spec.archiveRef != "" {
		builder.SetArchiveRef(spec.archiveRef)
	}
	return builder.SaveX(f.ctx)
}

// requireCount 调用待实现入口并核对实际清理数量。
func (f *exportExpiryFixture) requireCount(t *testing.T, at time.Time, want int) {
	t.Helper()
	got, err := perstore.CleanExpiredExports(f.ctx, f.db, at)
	ensure(t, err)
	if got != want {
		t.Fatalf("清理数量期望 %d 实际 %d，时刻 %s", want, got, at.Format(time.RFC3339Nano))
	}
}

// requireState 同时核对三类文件状态和物理对象存在性。
func (f *exportExpiryFixture) requireState(t *testing.T, cleaned bool) {
	t.Helper()
	state := "READY"
	// 到期临时名册只改变状态，其他两类始终不变。
	if cleaned {
		state = "CLEANED"
	}
	f.requireArtifact(t, f.expired, state)
	f.requireArtifact(t, f.current, "READY")
	f.requireArtifact(t, f.payroll, "ISSUED")
	requireExportExpiryFile(t, filepath.Join(f.dir, f.expired.material.Key), !cleaned)
	requireExportExpiryFile(t, filepath.Join(f.dir, f.current.material.Key), true)
	requireExportExpiryFile(t, filepath.Join(f.dir, f.payroll.material.Key), true)
}

// requireArtifact 回读文件及原批次，防止清理误删受理历史。
func (f *exportExpiryFixture) requireArtifact(t *testing.T, item exportExpiryEntry, state string) {
	t.Helper()
	got := f.db.HcmPerArtifact.GetX(f.ctx, item.artifact.ID)
	if got.State != state {
		t.Fatalf("文件状态期望 %s 实际 %s", state, got.State)
	}
	requireExportExpiryFrozen(t, item, got)
	batch := f.db.HcmPerBatch.GetX(f.ctx, item.batch.ID)
	if batch.Kind != item.batch.Kind || batch.Digest != item.batch.Digest {
		t.Fatal("清理后原批次或批次摘要发生变化")
	}
}

// requireExportExpiryFrozen 核对摘要、清单、版本、截止和归档引用均未漂移。
func requireExportExpiryFrozen(t *testing.T, item exportExpiryEntry, got *ent.HcmPerArtifact) {
	t.Helper()
	want := item.artifact
	if got.BatchID != want.BatchID || got.FileID != want.FileID || got.FileVersion != want.FileVersion || got.Digest != want.Digest {
		t.Fatal("清理后文件摘要或不可变引用发生变化")
	}
	if !equalExportExpiryManifest(t, got.Manifest, want.Manifest) {
		t.Fatal("清理后非敏感清单发生变化")
	}
	// 所有样本均设置截止，归档引用也必须逐字保留。
	if got.ExpiresAt == nil || !got.ExpiresAt.Equal(*want.ExpiresAt) {
		t.Fatal("清理后文件截止时刻发生变化")
	}
	if (got.ArchiveRef == nil) != (want.ArchiveRef == nil) || want.ArchiveRef != nil && *got.ArchiveRef != *want.ArchiveRef {
		t.Fatal("正式文件的归档引用未保留")
	}
}

// equalExportExpiryManifest 按 JSON 语义比较数据库回读清单。
func equalExportExpiryManifest(t *testing.T, got, want []byte) bool {
	t.Helper()
	var actual, expected map[string]any
	ensure(t, json.Unmarshal(got, &actual))
	ensure(t, json.Unmarshal(want, &expected))
	return reflect.DeepEqual(actual, expected)
}

// requireExportExpiryFile 断言私有物理文件按预期存在或已删除。
func requireExportExpiryFile(t *testing.T, path string, exists bool) {
	t.Helper()
	_, err := os.Stat(path)
	if exists {
		ensure(t, err)
		return
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("到期物理文件仍然存在或读取失败：%v", err)
	}
}
