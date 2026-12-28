// 合成长期未决用途与已清历史，检查下一轮是否能越过整轮上限。
package service

import (
	"context"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
	"time"
)

// TestPER0056FairScan 前五百条长期待核时，后面的到期件仍要取得机会。
func TestPER0056FairScan(t *testing.T) {
	f := dueFacts56(t)
	f.prefix56("OPEN")
	f.write56(t)
	deps := DuePurgeDeps{At: purgeDueAt, Journal: f.journal, Progress: &PurgeProgress{}, dispatchNow: func() time.Time { return purgeDueAt }}
	for i := range 2 {
		n, err := RunDuePurgesWith(f.ctx, f.db, f.keys, deps)
		if n != i {
			t.Fatalf("第 %d 轮处理数量错误 %d", i+1, n)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	f.assertPurged56(t)
}

// prefix56 一次建立已达单轮预算的独立用途。
func (f *dueFixture56) prefix56(state string) {
	obj := f.db.HcmPerSecret.Create().SetID(9001).SetTenantID(1).SetUID("prefix").SetKeyVersion(1).SetItem("ASSET").SetDigest(digest56("prefix"))
	if state == "CLOSED" {
		obj.SetEraseState("PURGED").SetEraseEpoch(1).SetPurgedAt(purgeDueLast)
	} else {
		obj.SetCipher([]byte("synthetic-prefix"))
	}
	obj.ExecX(f.ctx)
	// 同一原件保留大量用途，避免把缺失原件当作已清历史。
	var rows []*ent.HcmPerRetentionCreate
	for i := range purgeDuePages * purgeDuePage {
		b := f.db.HcmPerRetention.Create().SetTenantID(1).SetBookID(2).SetSecretID(9001).SetScopeKey(fmt.Sprintf("prefix/%d", i)).
			SetFromAt(purgeDueLast).SetSubjectKey("waiting").SetCompanyKey("synthetic").SetState(state)
		if state == "CLOSED" {
			b.SetClosedAt(purgeDueLast)
		}
		rows = append(rows, b)
	}
	f.db.HcmPerRetention.CreateBulk(rows...).ExecX(f.ctx)
}

// TestPER0056ClosedScan 已清历史不占首轮名额，批量查底件失败不得静默当作无待办。
func TestPER0056ClosedScan(t *testing.T) {
	f := dueFacts56(t)
	f.prefix56("CLOSED")
	f.write56(t)
	f.addMixed56(t)
	f.grantLeader56(t)
	deps := DuePurgeDeps{At: purgeDueAt, Journal: f.journal, Progress: &PurgeProgress{}, dispatchNow: func() time.Time { return purgeDueAt }}
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, deps); err != nil || f.db.HcmPerDelivery.Query().CountX(f.ctx) != 1 {
		t.Fatal("本轮未接办", err)
	}
	// 查询中断与确实没有开放件分别处理。
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	task := purgeDue{repo: data.PurgeRepo{Store: f.store}}
	if _, err := task.closedPage(ctx, 1, []*ent.HcmPerRetention{{SecretID: f.ref.ID}}, map[int64]bool{}); err == nil {
		t.Fatal("底件读取故障被吞掉")
	}
}

// TestPER0056RetryCounts 两个领取者都已拿到同一份已封底清单，只有提交者可以计数。
func TestPER0056RetryCounts(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	repo := data.PurgeAssemblyWithOptions(data.PurgeAssemblyOptions{DB: f.db, Keys: f.keys, Tenant: 1, Journal: f.journal, At: purgeDueAt})
	if _, err := repo.Seal(f.ctx, f.ref); err != nil {
		t.Fatal(err)
	}
	task := purgeDue{repo: repo, svc: PurgeService{Store: repo, WithLock: directLock}}
	rows, err := task.retryRows(f.ctx, 1, 0)
	if err != nil || len(rows) != 1 {
		t.Fatal("未领取同一封底件", err)
	}
	// 共享同一页候选，模拟领取完成后的并发重试。
	results := make(chan purgeRun56, 2)
	for range 2 {
		go func() { n, e := task.retryPage(f.ctx, 1, rows); results <- purgeRun56{n, e} }()
	}
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.total+b.total != 1 || f.journal.stageCount("PURGED") != 1 {
		t.Fatal("回读重复计数", a, b)
	}
}

// TestPER0056NoticeCounts 当日无新增投递时返回零。
func TestPER0056NoticeCounts(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.addMixed56(t)
	f.grantLeader56(t)
	if n, err := f.runDue56(t); err != nil || n != 1 {
		t.Fatal("未记录新增投递", n, err)
	}
	if n, err := f.runDue56(t); err != nil || n != 0 {
		t.Fatal("同日无新投递仍计数", n, err)
	}
}

// TestPER0056FailedRetryScan 前五百件因缺删除器反复失败，下一轮仍应清掉第 501 件并在尾页后回绕。
func TestPER0056FailedRetryScan(t *testing.T) {
	f := dueFacts56(t)
	f.retryPrefix56()
	f.write56(t)
	repo := data.PurgeAssemblyWithOptions(data.PurgeAssemblyOptions{DB: f.db, Keys: f.keys, Tenant: 1, Journal: f.journal, At: purgeDueAt})
	if _, err := repo.Seal(f.ctx, f.ref); err != nil {
		t.Fatal(err)
	}
	// 第一、三轮必须保留失败报警，第二轮只处理真实可清的尾件。
	task := purgeDue{repo: repo, progress: &PurgeProgress{}, svc: PurgeService{Store: repo, WithLock: directLock}}
	for i, want := range []int{0, 1, 0} {
		n, err := task.retry(f.ctx, 1)
		if n != want || want == 0 && !errors.Is(err, ErrPurgeStorage) || want == 1 && err != nil {
			t.Fatalf("第 %d 轮重试和报警不符 %d %v", i+1, n, err)
		}
	}
	f.assertPurged56(t)
}

// retryPrefix56 使用单独的删除中对象占满首轮重试名额。
func (f *dueFixture56) retryPrefix56() {
	var rows []*ent.HcmPerSecretCreate
	for i := range purgeDuePages * purgeDuePage {
		key := fmt.Sprintf("synthetic-pending-%d", i)
		rows = append(rows, f.db.HcmPerSecret.Create().SetTenantID(1).SetUID(key).SetKeyVersion(1).SetItem("ASSET").
			SetDigest(digest56(key)).SetObjectKey(key).SetEraseState("DELETING").SetEraseEpoch(1))
	}
	f.db.HcmPerSecret.CreateBulk(rows...).ExecX(f.ctx)
}

// slowRetry56 模拟首件在对象锁等待至本轮预算耗尽。
func (f *dueFixture56) slowRetry56(uid string) int64 {
	return f.db.HcmPerSecret.Create().SetTenantID(1).SetUID(uid).SetKeyVersion(1).SetItem("ASSET").
		SetDigest(digest56(uid)).SetCipher([]byte("synthetic")).SetEraseState("SEALED").SetEraseEpoch(1).SaveX(f.ctx).ID
}

// timedSweep56 只让特定重试件占满截止前的预算，其他件使用真实仓储。
func (f *dueFixture56) timedSweep56(progress *PurgeProgress, slow ...int64) (int, error) {
	ctx, cancel := context.WithTimeout(f.ctx, 400*time.Millisecond)
	defer cancel()
	lock := func(ctx context.Context, k per.PurgeKey, run func(context.Context) error) error {
		for _, id := range slow {
			if k.ID == id {
				<-ctx.Done()
				return ctx.Err()
			}
		}
		return run(ctx)
	}
	return RunDuePurgesWith(ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt, Progress: progress, Journal: f.journal, WithLock: lock, dispatchNow: func() time.Time { return purgeDueAt }})
}

// TestPER0056TimeoutResume 短页首件超时后，次轮从实际尝试的对象之后开始。
func TestPER0056TimeoutResume(t *testing.T) {
	f := dueFacts56(t)
	slow := f.slowRetry56("first")
	f.write56(t)
	repo := data.PurgeAssemblyWithOptions(data.PurgeAssemblyOptions{DB: f.db, Keys: f.keys, Tenant: 1, Journal: f.journal, At: purgeDueAt})
	if _, err := repo.Seal(f.ctx, f.ref); err != nil {
		t.Fatal(err)
	}
	progress := &PurgeProgress{}
	if n, err := f.timedSweep56(progress, slow); n != 0 || err == nil || f.row56().EraseState != "SEALED" {
		t.Fatal("首轮未在首件超时", n, err)
	}
	// 第二件的清除不得依赖首件成功。
	if n, err := f.timedSweep56(progress, slow); n != 1 || err != nil {
		t.Fatal("次轮仍被首件阻塞", n, err)
	}
	f.assertPurged56(t)
}

// TestPER0056TimeoutDispatch 连续两件分别占满两轮时，关闭队列仍应先获得机会。
func TestPER0056TimeoutDispatch(t *testing.T) {
	f := dueFacts56(t)
	first, second := f.slowRetry56("first"), f.slowRetry56("second")
	f.write56(t)
	f.addMixed56(t)
	f.grantLeader56(t)
	repo := data.PurgeAssemblyWithOptions(data.PurgeAssemblyOptions{DB: f.db, Keys: f.keys, Tenant: 1, Journal: f.journal, At: purgeDueAt})
	if key, err := repo.Seal(f.ctx, f.ref); err != nil || key.Epoch != 0 {
		t.Fatal("未准备待接办混件", key, err)
	}
	// 第二轮即使重试阶段再次超时，也必须完成前一轮遗漏的接办。
	progress := &PurgeProgress{}
	for i := range 2 {
		n, err := f.timedSweep56(progress, first, second)
		if err == nil || n != i || f.db.HcmPerDelivery.Query().CountX(f.ctx) != i {
			t.Fatal("接办未获轮换机会", i, n, err)
		}
	}
}

// TestPER0056TimeoutTenants 每个企业的每个阶段都应有机会优先使用整轮预算。
func TestPER0056TimeoutTenants(t *testing.T) {
	progress := &PurgeProgress{}
	seen := map[purgePhase]bool{}
	for range 6 {
		phases := progress.phases([]int64{1, 2})
		if len(phases) != 6 || seen[phases[0]] {
			t.Fatal("反复从同一企业或阶段开始", phases)
		}
		seen[phases[0]] = true
		progress.resume(phases[1])
	}
}
