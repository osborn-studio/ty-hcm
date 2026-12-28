// 导入暂存件从正式定时入口按原截止封闭和清理，重复与并发不得产生第二份结果。
package service

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpart"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperupload"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// errSweepNoProgress57 表示本轮调度未产生任何进度，测试不能静默吞掉。
var errSweepNoProgress57 = errors.New("暂存清理未产生进度")

// TestPER0057ScheduledSweep 过期上传先封闭再清理，重复与并发只保留同一回执。
func TestPER0057ScheduledSweep(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.seedSweep56()
	upload, key := f.stagedSweep56(t)
	concurrentFirstSweep57(t, f, upload.ID)
	f.assertSwept57(t, upload.ID, key)
	repeatSweep57(t, f, upload.ID, key)
}

// concurrentFirstSweep57 首次清理前同时启动两个调度方，回执版本只推进一次。
func concurrentFirstSweep57(t *testing.T, f *dueFixture56, id int64) {
	t.Helper()
	initial := f.partVersion57(id)
	if err := concurrentSweepRuns57(t, f); err != nil {
		t.Fatal("首次并发暂存清理失败", err)
	}
	// 封闭与回填各升一版，竞争方不得重复推进。
	if got := f.partVersion57(id); got != initial+2 {
		t.Fatalf("首次并发产生重复回执版本：%d %d", got, initial)
	}
}

// sweepOnce57 执行一轮暂存清理，必须有实际进度且无错误。
func sweepOnce57(f *dueFixture56) error {
	done, err := RunDueUploadSweeps(f.ctx, f.db, f.keys, purgeDueAt)
	if err == nil && done == 0 {
		return errSweepNoProgress57
	}
	return err
}

// concurrentSweepRuns57 共用启动屏障并发执行清理，任一错误即失败。
func concurrentSweepRuns57(t *testing.T, f *dueFixture56) error {
	t.Helper()
	start := make(chan struct{}) // 两个调度方同时进入
	results := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			results <- sweepOnce57(f)
		}()
	}
	close(start) // 释放竞争方，结果分别回传
	var first error
	for range 2 {
		if err := <-results; err != nil && first == nil {
			first = err
		}
	}
	return first
}

// partVersion57 读取当前分块回执版本。
func (f *dueFixture56) partVersion57(id int64) int64 {
	return f.db.HcmPerPart.Query().Where(hcmperpart.UploadID(id)).OnlyX(f.ctx).Version
}

// repeatSweep57 重复对账不升版，并发结束仍只有同一物理清理结果。
func repeatSweep57(t *testing.T, f *dueFixture56, id int64, key string) {
	t.Helper()
	version := f.partVersion57(id)
	if _, err := RunDueUploadSweeps(f.ctx, f.db, f.keys, purgeDueAt); err != nil {
		t.Fatal("重复清理回查失败", err)
	}
	// 顺序回查不得产生第二份回执。
	if got := f.partVersion57(id); got != version {
		t.Fatal("重复清理产生第二份回执", got, version)
	}
	concurrentRepeatSweep57(t, f)
	f.assertSwept57(t, id, key)
}

// concurrentRepeatSweep57 两个调度方同时回查，不吞错误。
func concurrentRepeatSweep57(t *testing.T, f *dueFixture56) {
	t.Helper()
	// 重复并发也只回读原回执，错误不能被丢弃。
	if err := concurrentSweepRuns57(t, f); err != nil {
		t.Fatal("重复并发暂存清理失败", err)
	}
}

// seedSweep56 登记本企业唯一的暂存清理作业身份。
func (f *dueFixture56) seedSweep56() {
	f.db.HcmCase.Create().SetID(8).SetTenantID(1).SetBookID(2).SetCompanyKey("synthetic").SetBusinessCode("PER").SetObjectKey("sweep").SetCurrentNo(1).ExecX(f.ctx)
	rev := f.revision56(8, "maintenance", "APPROVED", "synthetic")
	f.db.HcmExecution.Create().SetTenantID(1).SetBookID(2).SetRevisionID(rev).SetInitiatorBindingID(9).SetOwnerMemberID(3).
		SetInstructionKey("sweep").SetExecutorKey("synthetic").SetHandlerCode("PER_UPLOAD_SWEEP").SetEffectKey("SWEEP").
		SetInputDigest(digest56("sweep")).SetDueAt(purgeDueLast).SetState("READY").ExecX(f.ctx)
}

// stagedSweep56 造一条已经超过 24 小时的上传及真实私有分块。
func (f *dueFixture56) stagedSweep56(t *testing.T) (*ent.HcmPerUpload, string) {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	upload := f.db.HcmPerUpload.Create().SetTenantID(1).SetBookID(2).SetMemberID(7).SetBindingID(9).SetActorKey("synthetic").SetCommandID(f.cmd).
		SetRootID(1).SetAttempt(1).SetTargetKey("import").SetFirstAt(purgeDueLast).SetDeadline(purgeDueLast.AddDate(0, 0, 1)).
		SetExpectedDigest(digest56("upload")).SetState("RECEIVING").SaveX(f.ctx)
	if upload.RootID != upload.ID {
		f.db.HcmPerUpload.UpdateOneID(upload.ID).SetRootID(upload.ID).ExecX(f.ctx)
	}
	// 分块只通过既有私有材料根写入，测试不接触外部对象。
	area := perstore.PartArea{Tenant: 1, Upload: upload.ID}
	key := area.NewKey()
	if err := area.Put(key, []byte("synthetic-part")); err != nil {
		t.Fatal(err)
	}
	f.db.HcmPerPart.Create().SetTenantID(1).SetBookID(2).SetUploadID(upload.ID).SetOrdinal(1).SetObjectKey(key).
		SetDigest(digest56("part")).SetSizeBytes(14).SetState("READY").ExecX(f.ctx)
	return upload, key
}

// assertSwept57 上传保持已封闭、分块登记已清且物理对象不可再读。
func (f *dueFixture56) assertSwept57(t *testing.T, id int64, key string) {
	t.Helper()
	upload := f.db.HcmPerUpload.GetX(f.ctx, id)
	part := f.db.HcmPerPart.Query().Where(hcmperpart.UploadID(id)).OnlyX(f.ctx)
	if upload.State != "EXPIRED" || part.State != "PURGED" {
		t.Fatal("暂存件未完成封闭清理")
	}
	if _, err := (perstore.PartArea{Tenant: 1, Upload: id}).Sealed(key); err == nil {
		t.Fatal("暂存物理件仍可读取")
	}
}

// TestPER0057ScheduledSweepOpen 未到期上传不得被定时入口封闭。
func TestPER0057ScheduledSweepOpen(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.seedSweep56()
	upload, _ := f.stagedSweep56(t)
	f.db.HcmPerUpload.UpdateOneID(upload.ID).SetDeadline(purgeDueAt.AddDate(0, 0, 1)).ExecX(f.ctx)
	if done, err := RunDueUploadSweeps(f.ctx, f.db, f.keys, purgeDueAt); err != nil || done != 0 {
		t.Fatal("未到期暂存件被处理", done, err)
	}
	if got := f.db.HcmPerUpload.GetX(f.ctx, upload.ID).State; got != "RECEIVING" {
		t.Fatal("未到期上传状态改变", got)
	}
	if got := f.db.HcmPerPart.Query().Where(hcmperpart.UploadID(upload.ID)).OnlyX(f.ctx).State; got != "READY" {
		t.Fatal("未到期分块状态改变", got)
	}
}

// TestPER0057ScheduledSweepMissingJob 未登记清理作业时不得直接触碰暂存件。
func TestPER0057ScheduledSweepMissingJob(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	upload, _ := f.stagedSweep56(t)
	if done, err := RunDueUploadSweeps(f.ctx, f.db, f.keys, purgeDueAt); err == nil || done != 0 {
		t.Fatal("无清理作业身份仍处理暂存件", done, err)
	}
	if got := f.db.HcmPerUpload.GetX(f.ctx, upload.ID).State; got != "RECEIVING" {
		t.Fatal("缺作业身份仍改变上传", got)
	}
	if n := f.db.HcmPerUpload.Query().Where(hcmperupload.ID(upload.ID)).CountX(f.ctx); n != 1 {
		t.Fatal("暂存件行被改动")
	}
}
