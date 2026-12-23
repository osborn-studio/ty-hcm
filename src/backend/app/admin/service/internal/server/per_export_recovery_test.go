// 过期未结的导出受理须释放同范围互斥，物理摘要漂移的到期对象不得误删。
package server_test

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	// 批次、命令、清单和切片均在真实隔离库中回读。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperartifact"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperslice"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exportActiveSpec 描述一笔尚未结办的导出受理。
type exportActiveSpec struct {
	kind    string     // 导出种类
	state   string     // 未结阶段
	scope   string     // 同范围互斥摘要
	lease   *time.Time // 处理租期终点，未开始时为空
	expires time.Time  // 办理截止
}

// exportActiveEntry 保存一笔未结受理的原命令及其真实受理清单文件。
type exportActiveEntry struct {
	file    exportExpiryEntry // 原批、底座文件、清单记录及物理对象
	command *ent.HcmCommand   // 受理时的原命令
}

// exportRecovery 在到期样本上保存两笔过期未结受理和一笔未到期对照。
type exportRecovery struct {
	*exportExpiryFixture                   // 真实企业、账套、私有目录及清理计数
	stalled              exportActiveEntry // 取件截止已到且从未领取
	abandoned            exportActiveEntry // 租期已过的处理中原批
	control              exportActiveEntry // 未到期对照
}

// TestPERExportExpiredActive 到期的未结受理释放同范围互斥，未到期对照保持原样。
func TestPERExportExpiredActive(t *testing.T) {
	f := newExportRecovery(t)
	// 截止前一微秒：三笔受理、清单文件及同范围占用均不处理。
	f.requireCount(t, f.expires.Add(-time.Microsecond), 0)
	f.requirePending(t)
	// 等于截止：清理两份受理清单，两笔原批失效并释放各自范围。
	f.requireCount(t, f.expires, 2)
	done := f.requireExpired(t)
	reopened := f.requireReopened(t)
	f.requireControlHeld(t)
	// 重复清理不再计数，失效版本、对照和重新受理均不再变化。
	f.requireCount(t, f.expires, 0)
	requireExportVersions(t, done, f.requireExpired(t))
	f.requireControlHeld(t)
	f.requireReopenedHeld(t, reopened)
}

// TestPERExportCleanupMismatch 物理文件摘要漂移时，到期清理不得删除错误内容，并须报告失败。
func TestPERExportCleanupMismatch(t *testing.T) {
	f := newExportExpiryFixture(t)
	item := f.create(t, exportExpirySpec{kind: "EXPORT", state: "READY", expires: f.expires})
	path := filepath.Join(f.dir, item.material.Key)
	original, drifted := tamperExportFile(t, path, item.material.Size)
	requireExportDrifted(t, item.material)
	// 到期清理必须报告失败：不删除错误内容，不计入件数，也不登记为已清理。
	got, err := perstore.CleanExpiredExports(f.ctx, f.db, f.expires)
	f.requireMismatchReported(t, item, got, err)
	requireExportFileContent(t, path, drifted)
	// 恢复原文后下一轮才能删除，并登记为已清理。
	ensure(t, os.WriteFile(path, original, 0600))
	f.requireCount(t, f.expires, 1)
	f.requireArtifact(t, item, "CLEANED")
	requireExportExpiryFile(t, path, false)
}

// newExportRecovery 复用到期样本的企业、账套和私有目录，登记两笔过期未结受理及对照。
func newExportRecovery(t *testing.T) *exportRecovery {
	t.Helper()
	f := &exportRecovery{exportExpiryFixture: newExportExpiryFixture(t)}
	// 未开始批次已被领取入口拒绝，只能等待到期处理。
	f.stalled = f.createActive(t, exportActiveSpec{kind: "EXPORT", state: "RECEIVED", scope: strings.Repeat("d", 64), expires: f.expires})
	// 处理中批次沿用真实的两分钟租期，租期与取件截止均已成为过去。
	lease := f.expires.Add(-24*time.Hour + 2*time.Minute)
	f.abandoned = f.createActive(t, exportActiveSpec{kind: "PAYROLL", state: "PROCESSING", scope: strings.Repeat("e", 64), lease: &lease, expires: f.expires})
	// 对照批次同样处理中，租期仍有效且取件截止晚一小时。
	live := f.expires.Add(2 * time.Minute)
	f.control = f.createActive(t, exportActiveSpec{kind: "EXPORT", state: "PROCESSING", scope: strings.Repeat("f", 64), lease: &live, expires: f.expires.Add(time.Hour)})
	return f
}

// createActive 暂存真实的 JSON 清单文件，并登记未结原批、底座文件和 READY 清单记录。
func (f *exportRecovery) createActive(t *testing.T, spec exportActiveSpec) exportActiveEntry {
	t.Helper()
	material, err := perstore.StageImport("json", []byte(`{"version":1}`))
	ensure(t, err)
	command := f.createCommand(t, spec.kind, material.Key)
	batch, err := f.createActiveBatch(command, spec)
	ensure(t, err)
	item := exportActiveEntry{file: exportExpiryEntry{batch: batch, file: f.createFile(t, material), material: material}, command: command}
	// 受理清单取件截止随原批，尚未生成成品和名册切片。
	item.file.artifact = f.createManifest(item)
	return item
}

// createActiveBatch 按真实受理登记未结批次，输入摘要沿用原命令。
func (f *exportRecovery) createActiveBatch(command *ent.HcmCommand, spec exportActiveSpec) (*ent.HcmPerBatch, error) {
	create := f.db.HcmPerBatch.Create().SetTenantID(f.book.TenantID).SetBookID(f.book.ID).SetKind(spec.kind).
		SetOwnerID(int64(f.owner)).SetBindingID(f.binding).SetCommandID(command.ID).SetScopeDigest(spec.scope).
		SetSnapshotVersion(1).SetCriteria([]byte(`{"version":1}`)).SetDigest(command.RequestDigest).
		SetState(spec.state).SetCreatedAt(spec.expires.Add(-24 * time.Hour)).SetExpiresAt(spec.expires)
	// 未开始批次不得带租期，处理中批次必须带租期。
	if spec.lease != nil {
		create.SetLeaseUntil(*spec.lease)
	}
	return create.Save(f.ctx)
}

// createManifest 为未结受理登记 READY 的受理清单记录，取件截止随原批。
func (f *exportRecovery) createManifest(item exportActiveEntry) *ent.HcmPerArtifact {
	entry := item.file
	return f.db.HcmPerArtifact.Create().SetTenantID(entry.batch.TenantID).SetBookID(entry.batch.BookID).SetBatchID(entry.batch.ID).
		SetKind("MANIFEST").SetFileID(int64(entry.file.ID)).SetFileVersion(entry.material.Version).SetDigest(entry.material.Digest).
		SetManifest([]byte(`{"version":1,"count":1}`)).SetState("READY").SetExpiresAt(entry.batch.ExpiresAt).SaveX(f.ctx)
}

// requirePending 清理前三笔受理均保持原样，各自范围仍被未结受理占用。
func (f *exportRecovery) requirePending(t *testing.T) {
	t.Helper()
	// 过期但尚未清理的受理同样占用范围，此时同范围不能重新受理。
	for _, item := range []exportActiveEntry{f.stalled, f.abandoned, f.control} {
		f.requireActive(t, item)
		f.requireScope(t, item, true)
	}
	f.requireNoOutputs(t)
}

// requireActive 未结受理的原批保持原样，原命令和 READY 清单文件完整保留。
func (f *exportRecovery) requireActive(t *testing.T, item exportActiveEntry) {
	t.Helper()
	got := f.requireBatchHeld(t, item.file.batch)
	f.requireCommand(t, item, got)
	f.requireManifest(t, item.file, "READY", true)
}

// requireBatchHeld 回读仍未结办的原批，阶段、版本、租期和终结时刻须与受理时一致。
func (f *exportRecovery) requireBatchHeld(t *testing.T, want *ent.HcmPerBatch) *ent.HcmPerBatch {
	t.Helper()
	got := f.db.HcmPerBatch.GetX(f.ctx, want.ID)
	// 未结批次不得推进版本、改写租期或登记终结时刻。
	if got.State != want.State || got.Version != want.Version || got.FinishedAt != nil || !equalExportLease(got.LeaseUntil, want.LeaseUntil) {
		t.Fatalf("未结受理发生变化：阶段 %s 版本 %d 租期 %v", got.State, got.Version, got.LeaseUntil)
	}
	return got
}

// requireCommand 原受理命令不得删除或改写，批次仍指向原命令。
func (f *exportRecovery) requireCommand(t *testing.T, item exportActiveEntry, batch *ent.HcmPerBatch) {
	t.Helper()
	want, got := item.command, f.db.HcmCommand.GetX(f.ctx, item.command.ID)
	// 按号重放和回查依赖的身份字段必须逐项保留。
	if batch.CommandID != want.ID || got.RequestKey != want.RequestKey || got.ObjectKey != want.ObjectKey ||
		got.RequestDigest != want.RequestDigest || got.TraceID != want.TraceID || got.ActorKey != want.ActorKey {
		t.Fatal("清理删除或改写了原受理命令")
	}
}

// requireManifest 清单记录只允许状态变化，摘要、引用、清单和截止均冻结，物理文件按预期存在。
func (f *exportRecovery) requireManifest(t *testing.T, item exportExpiryEntry, state string, exists bool) {
	t.Helper()
	got := f.db.HcmPerArtifact.GetX(f.ctx, item.artifact.ID)
	if got.Kind != "MANIFEST" || got.State != state {
		t.Fatalf("受理清单记录状态期望 %s 实际 %s", state, got.State)
	}
	// 摘要、引用、清单和截止属于受理凭据，清理前后逐项冻结。
	requireExportExpiryFrozen(t, item, got)
	requireExportExpiryFile(t, filepath.Join(f.dir, item.material.Key), exists)
}

// requireExpired 两笔过期原批均已失效，且仍没有成品或名册切片。
func (f *exportRecovery) requireExpired(t *testing.T) []*ent.HcmPerBatch {
	t.Helper()
	f.requireNoOutputs(t)
	return []*ent.HcmPerBatch{f.requireBatchExpired(t, f.stalled), f.requireBatchExpired(t, f.abandoned)}
}

// requireBatchExpired 过期未结的原批转为失效：有终结时刻、版本前进、租期清空，原命令和清单凭据保留。
func (f *exportRecovery) requireBatchExpired(t *testing.T, item exportActiveEntry) *ent.HcmPerBatch {
	t.Helper()
	want := item.file.batch
	got := f.db.HcmPerBatch.GetX(f.ctx, want.ID)
	// 失效是终态：终结时刻不早于受理，租期必须清空，版本至少前进一次。
	if got.State != "EXPIRED" || got.LeaseUntil != nil || got.Version <= want.Version || got.FinishedAt == nil || got.FinishedAt.Before(got.CreatedAt) {
		t.Fatalf("过期未结批次未失效：阶段 %s 版本 %d 租期 %v 终结 %v", got.State, got.Version, got.LeaseUntil, got.FinishedAt)
	}
	f.requireCommand(t, item, got)
	f.requireManifest(t, item.file, "CLEANED", false)
	return got
}

// requireNoOutputs 三笔受理均只有受理清单，没有成品文件，也没有名册切片。
func (f *exportRecovery) requireNoOutputs(t *testing.T) {
	t.Helper()
	ids := []int64{f.stalled.file.batch.ID, f.abandoned.file.batch.ID, f.control.file.batch.ID}
	products, err := f.db.HcmPerArtifact.Query().Where(hcmperartifact.BatchIDIn(ids...), hcmperartifact.Kind("ROSTER")).Count(f.ctx)
	ensure(t, err)
	// 切片只允许追加，清理前后均应为零。
	pieces, err := f.db.HcmPerSlice.Query().Where(hcmperslice.BatchIDIn(ids...)).Count(f.ctx)
	ensure(t, err)
	if products != 0 || pieces != 0 {
		t.Fatalf("未结受理意外存在成品 %d 或名册切片 %d", products, pieces)
	}
}

// requireControlHeld 未到期对照的原批、原命令、READY 清单和范围占用均不因清理改变。
func (f *exportRecovery) requireControlHeld(t *testing.T) {
	t.Helper()
	f.requireActive(t, f.control)
	f.requireScope(t, f.control, true)
}

// requireReopened 两笔原批失效后，各自相同的范围可以重新受理。
func (f *exportRecovery) requireReopened(t *testing.T) []*ent.HcmPerBatch {
	t.Helper()
	return []*ent.HcmPerBatch{f.requireScope(t, f.stalled, false), f.requireScope(t, f.abandoned, false)}
}

// requireReopenedHeld 重新受理的批次尚未到期，重复清理不得改变其阶段和版本。
func (f *exportRecovery) requireReopenedHeld(t *testing.T, reopened []*ent.HcmPerBatch) {
	t.Helper()
	// 新受理的截止在二十四小时之后，不应被重复清理波及。
	for _, batch := range reopened {
		f.requireBatchHeld(t, batch)
	}
}

// requireScope 核对相同范围能否重新受理：仍被占用时只接受同范围唯一索引冲突。
func (f *exportRecovery) requireScope(t *testing.T, item exportActiveEntry, taken bool) *ent.HcmPerBatch {
	t.Helper()
	batch, err := f.acceptAgain(t, item)
	if taken {
		// 其他约束或校验失败都不能冒充范围互斥。
		requireExportScopeTaken(t, err)
		return nil
	}
	ensure(t, err)
	return batch
}

// acceptAgain 按原批的企业、账套、种类和范围摘要登记另一笔未开始的受理。
func (f *exportRecovery) acceptAgain(t *testing.T, item exportActiveEntry) (*ent.HcmPerBatch, error) {
	t.Helper()
	origin := item.file.batch
	command := f.createCommand(t, origin.Kind, rand.Text())
	// 新受理从截止时刻起算二十四小时有效期。
	spec := exportActiveSpec{kind: origin.Kind, state: "RECEIVED", scope: origin.ScopeDigest, expires: f.expires.Add(24 * time.Hour)}
	return f.createActiveBatch(command, spec)
}

// requireExportScopeTaken 只接受 ux_per_batch_active 的唯一冲突，排除其他约束或校验失败。
func requireExportScopeTaken(t *testing.T, err error) {
	t.Helper()
	if !ent.IsConstraintError(err) || !strings.Contains(err.Error(), "ux_per_batch_active") {
		t.Fatalf("同范围重新受理应被 ux_per_batch_active 拒绝，实际 %v", err)
	}
}

// requireExportVersions 重复清理不得再次推进已失效原批的版本。
func requireExportVersions(t *testing.T, before, after []*ent.HcmPerBatch) {
	t.Helper()
	for i, batch := range before {
		// 失效已是终态，版本必须停在首次清理之后。
		if batch.Version != after[i].Version {
			t.Fatalf("重复清理再次推进失效批次 %d 的版本：%d 变为 %d", batch.ID, batch.Version, after[i].Version)
		}
	}
}

// equalExportLease 两个租期同为空或指向同一时刻才视为一致。
func equalExportLease(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Equal(*right)
}

// tamperExportFile 用等长的不同内容覆盖到期物理文件，使实际摘要偏离登记摘要。
func tamperExportFile(t *testing.T, path string, size uint64) (original, drifted []byte) {
	t.Helper()
	var err error
	// 大小保持一致，只有内容摘要发生漂移。
	if original, err = os.ReadFile(path); err != nil {
		t.Fatalf("读取到期物理文件失败：%v", err)
	}
	drifted = bytes.Repeat([]byte{'Z'}, int(size))
	ensure(t, os.WriteFile(path, drifted, 0600))
	return original, drifted
}

// requireExportDrifted 以项目自身的回读核对确认摘要确已漂移，内容不再与登记一致。
func requireExportDrifted(t *testing.T, material *perstore.MaterialObject) {
	t.Helper()
	if _, err := material.Bytes(); !errors.Is(err, roles.ErrConflict) {
		t.Fatalf("物理文件摘要未漂移或无法回读：%v", err)
	}
}

// requireMismatchReported 摘要漂移须报告失败且不计入清理件数，文件记录不得登记为已清理。
func (f *exportExpiryFixture) requireMismatchReported(t *testing.T, item exportExpiryEntry, got int, err error) {
	t.Helper()
	if err == nil || got != 0 {
		t.Fatalf("摘要漂移的到期文件须报告失败且不计数，实际 %d 件，错误 %v", got, err)
	}
	// 物理对象尚未删除，记录不能伪装成已清理。
	if stored := f.db.HcmPerArtifact.GetX(f.ctx, item.artifact.ID); stored.State == "CLEANED" {
		t.Fatal("未删除的摘要漂移文件被登记为已清理")
	}
}

// requireExportFileContent 到期对象未被删除时，物理文件须逐字节保留漂移后的内容。
func requireExportFileContent(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	ensure(t, err)
	if !bytes.Equal(got, want) {
		t.Fatal("摘要漂移的到期物理文件被删除或改写")
	}
}
