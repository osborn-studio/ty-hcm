// 库外事件副本未接入、回执缺口或进度不清时不得删除，测试用合成副本与回执。
package service

import (
	"cmp"
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/testdata/purgefixture"
	"slices"
	"sync"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per"
)

// journal56 是测试用连续事件副本，记录每次事件并核对对象版本。
type journal56 struct {
	purgefixture.Inventory                                              // 逐件合成盘点
	mu                     sync.Mutex                                   // 保护并发测试的连续水位。
	latest                 int64                                        // 企业最新可信水位。
	fail                   bool                                         // 模拟副本不可用或进度缺口。
	events                 map[per.PurgeKey]map[int64][]data.PurgeEvent // 已复制事件的对象版本。
	appends                int                                          // 本次实际复制事件数。
	stages                 map[string]int                               // 按阶段统计已复制事件数。
}

// newJournal56 从指定水位开始，初始无事件。
func newJournal56(latest int64) *journal56 {
	return &journal56{latest: latest, events: map[per.PurgeKey]map[int64][]data.PurgeEvent{}, stages: map[string]int{}}
}

// Current 只有连续可用的副本才返回最新水位。
func (j *journal56) Current(_ context.Context, _ *ent.Tx, tenant int64) (int64, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.fail || j.latest <= 0 || tenant <= 0 {
		return 0, data.ErrPurgePending
	}
	return j.latest, nil
}

// Append 复制事件并推进连续水位，模拟副本接收成功后才返回。
func (j *journal56) Append(_ context.Context, _ *ent.Tx, event data.PurgeEvent) (int64, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.fail || event.Key.Tenant <= 0 || event.Key.ID <= 0 || event.Version <= 0 {
		return 0, data.ErrPurgePending
	}
	// 同一对象按版本登记既有回执，再推进连续水位。
	byVersion := j.events[event.Key]
	if byVersion == nil {
		byVersion = map[int64][]data.PurgeEvent{}
		j.events[event.Key] = byVersion
	}
	byVersion[event.Version] = append(byVersion[event.Version], event)
	j.latest++
	j.appends++
	j.stages[event.Stage]++
	return j.latest, nil
}

// stageCount 返回指定阶段已复制的批次数。
func (j *journal56) stageCount(stage string) int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.stages[stage]
}

// Confirm 仅回读实际存入的批次。
func (j *journal56) Confirm(_ context.Context, _ *ent.Tx, q data.PurgeReceipt) ([]data.PurgeEvent, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.fail {
		return nil, data.ErrPurgePending
	}
	// 按指定阶段或版本筛选，零版取本代全部。
	var out []data.PurgeEvent
	for version, batches := range j.events[q.Key] {
		if q.Version != 0 && version != q.Version {
			continue
		}
		for _, e := range batches {
			if (q.Stage == "" || e.Stage == q.Stage) && (q.Through == 0 || q.Through == e.Through) {
				out = append(out, e)
			}
		}
	}
	// 同代跨行版的历史按独立水位交付。
	slices.SortFunc(out, func(a, b data.PurgeEvent) int { return cmp.Compare(a.Through, b.Through) })
	return out, nil
}

// seed 恢复或重试用例提供独立的既有事件，不推进当前水位。
func (j *journal56) seed(e data.PurgeEvent, through int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	e.Part, e.Total, e.Through = 1, 1, through
	if j.events[e.Key] == nil {
		j.events[e.Key] = map[int64][]data.PurgeEvent{}
	}
	j.events[e.Key][e.Version] = []data.PurgeEvent{e}
}

// TestPER0056ScheduledPending 未接入库外副本时不得清除，返回待处理而非成功。
func TestPER0056ScheduledPending(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt}); !errors.Is(err, data.ErrPurgePending) {
		t.Fatalf("缺少库外副本仍报非待处理：%v", err)
	}
	if row := f.row56(); row.EraseState != "OPEN" || row.EraseEpoch != 0 || f.row56().Cipher == nil {
		t.Fatal("缺少副本已改变或清除资料", row.EraseState, row.EraseEpoch)
	}
}

// TestPER0056ScheduledJournal 合成副本接收事件并核对版本后才允许完成清除。
func TestPER0056ScheduledJournal(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	journal := newJournal56(1)
	done, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt, Journal: journal})
	if err != nil || done == 0 || journal.appends < 2 {
		t.Fatalf("合成副本未完成清除：%d %v %d", done, err, journal.appends)
	}
	f.assertPurged56(t)
}

// TestPER0056ScheduledJournalGap 副本进度或回执缺失时必须停在待处理。
func TestPER0056ScheduledJournalGap(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	journal := newJournal56(1)
	journal.fail = true
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt, Journal: journal}); !errors.Is(err, data.ErrPurgePending) || f.row56().Cipher == nil {
		t.Fatalf("副本缺口仍清除或未报待处理：%v", err)
	}
	// 已封闭件重试时版本回执缺失也不得擦除。
	journal = newJournal56(1)
	f.journal = journal
	failSecondSecretUpdate(f)
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt, Journal: journal}); err == nil {
		t.Fatal("先建立封闭回执失败")
	}
	journal.events = map[per.PurgeKey]map[int64][]data.PurgeEvent{}
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt.Add(time.Second), Journal: journal}); !errors.Is(err, data.ErrPurgePending) || f.row56().Cipher == nil {
		t.Fatalf("回执缺失仍清除：%v", err)
	}
}

// storage56 模拟配置删除器后的查证与删除。
type storage56 struct {
	probes int        // 查证次数
	mutex  sync.Mutex // 合成对象互斥
}

// lock 覆盖准备、查证及回执提交，在合成存储内串行执行。
func (s *storage56) lock(ctx context.Context, _ per.PurgeKey, run func(context.Context) error) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return run(ctx)
}

// Erase 只用于外删路径，本测试不发送新意图。
func (s *storage56) Erase(context.Context, per.PurgeOrder) (per.PurgeResult, error) {
	return per.PurgeAbsent, nil
}

// Probe 查询原对象并确认已不存在。
func (s *storage56) Probe(context.Context, per.PurgeOrder) (per.PurgeResult, error) {
	if s.mutex.TryLock() {
		s.mutex.Unlock()
		return per.PurgeUnknown, errors.New("查证时未持对象锁")
	}
	s.probes++
	return per.PurgeAbsent, nil
}

// TestPER0056ScheduledDeletingProbe 删除中件配置删除器后按原版本查证并完成清除。
func TestPER0056ScheduledDeletingProbe(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.deleting56(t)
	// 对比缺锁和已持锁两次重试，第一次不得消费原意图。
	storage := &storage56{}
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt, Journal: f.journal, Objects: storage}); err == nil || storage.probes != 0 || f.row56().EraseState != "DELETING" {
		t.Fatal("缺少对象互斥仍查证或核销", err)
	}
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt, Journal: f.journal, Objects: storage, WithLock: storage.lock}); err != nil {
		t.Fatalf("删除中查证失败：%v", err)
	}
	if storage.probes != 1 || f.row56().EraseState != "PURGED" || f.row56().ObjectKey != nil {
		t.Fatalf("删除中未按原对象查证：%d %s", storage.probes, f.row56().EraseState)
	}
}

// TestPER0056ScheduledMixedNoLeaderHR 负责人没有有效人事办理权限时不派单并报错。
func TestPER0056ScheduledMixedNoLeaderHR(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.addMixed56(t)
	if _, err := f.runDue56(t); err == nil {
		t.Fatal("负责人无人事办理权限仍派单")
	}
	if n := f.db.HcmPerDelivery.Query().CountX(f.ctx); n != 0 {
		t.Fatalf("负责人无权限仍新增投递 %d", n)
	}
}

// TestPER0056ScheduledMixedRevokedHR 撤权或失效成员不能作为当前有效接办人。
func TestPER0056ScheduledMixedRevokedHR(t *testing.T) {
	for _, change := range []func(*dueFixture56){
		func(f *dueFixture56) {
			f.db.HcmDirectGrant.Update().SetRevokedAt(purgeDueAt.Add(-time.Hour)).ExecX(f.ctx)
		},
		func(f *dueFixture56) { f.db.Membership.UpdateOneID(7).SetStatus("DISABLED").ExecX(f.ctx) },
		// 只读、错店或字段不足的授权都不能办理。
		func(f *dueFixture56) { f.db.HcmDirectGrant.Update().SetActionCode("roster").ExecX(f.ctx) },
		func(f *dueFixture56) { f.db.HcmDirectGrant.Update().SetScopeKey("2").ExecX(f.ctx) },
		func(f *dueFixture56) { f.db.HcmDirectGrant.Update().SetFieldPolicy([]byte("{}")).ExecX(f.ctx) },
		func(f *dueFixture56) { f.db.HcmAccountEpoch.DeleteOneID(7).ExecX(f.ctx) },
		func(f *dueFixture56) { f.db.User.UpdateOneID(7).SetStatus("DISABLED").ExecX(f.ctx) },
	} {
		f := dueFacts56(t)
		f.write56(t)
		f.addMixed56(t)
		f.grantLeader56(t)
		// 先登记合法负责人，再单独施加一种失效条件。
		change(f)
		if _, err := f.runDue56(t); err == nil || f.db.HcmPerDelivery.Query().CountX(f.ctx) != 0 {
			t.Fatalf("失效负责人仍接办：%v", err)
		}
	}
}

// TestPER0056MixedBatchInactive 原批发起成员已失效时不能解析部门或派单。
func TestPER0056MixedBatchInactive(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.addMixed56(t)
	f.grantLeader56(t)
	f.db.HcmPerBatch.Create().SetID(3).SetTenantID(1).SetBookID(2).SetCommandID(f.cmd).SetKind("IMPORT").
		SetOwnerID(7).SetBindingID(9).SetScopeDigest(digest56("scope")).SetSnapshotVersion(1).SetCriteria([]byte("{}")).
		SetDigest(digest56("batch")).SetState("RECEIVED").SetExpiresAt(purgeDueAt.AddDate(1, 0, 0)).ExecX(f.ctx)
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	// 有效成员只能命中唯一原经办部门。
	org, err := data.MixedDepartment(f.ctx, tx, data.MixedSource{Tenant: 1, Book: 2, Batch: 3, At: purgeDueAt})
	if err != nil || org != 1 {
		t.Fatal("有效批次成员未定位部门", org, err)
	}
	// 成员失效后不得继续作为原批来源。
	f.db.Membership.UpdateOneID(7).SetStatus("DISABLED").ExecX(f.ctx)
	if _, err := data.MixedDepartment(f.ctx, tx, data.MixedSource{Tenant: 1, Book: 2, Batch: 3, At: purgeDueAt}); err == nil {
		t.Fatal("失效批次成员仍解析部门")
	}
}

// TestPER0056ScheduledSkipsArchive 旧系统迁出件或零代封闭件不由定时任务触碰。
func TestPER0056ScheduledSkipsArchive(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	// 模拟旧系统迁出的已封闭零代行；不能因无法取得新代次而反复报错。
	f.db.HcmPerSecret.UpdateOneID(f.ref.ID).SetEraseState("SEALED").SetEraseEpoch(0).ExecX(f.ctx)
	f.db.HcmPerRetention.Update().Where(u.SecretID(f.ref.ID)).SetState("CLOSED").SetClosedAt(time.Now().UTC()).ExecX(f.ctx)
	f.db.HcmPerArchiveMap.Create().SetTenantID(1).SetObjectKind("MIXED").SetRowID(f.ref.ID).SetEdition(1).
		SetFieldCode("ASSET").SetOriginalDigest(digest56("archive")).SetProofRef("archive-proof").SetState("MOVED").SetCommandID(1).
		SetSecretID(f.ref.ID).ExecX(f.ctx)
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt, Journal: f.journal}); err != nil {
		t.Fatalf("定时任务触碰旧迁出件：%v", err)
	}
	if row := f.row56(); row.EraseState != "SEALED" || row.EraseEpoch != 0 {
		t.Fatal("旧迁出件被定时任务改动", row.EraseState, row.EraseEpoch)
	}
}

// TestPER0056ScheduledDeletingAlert 删除中结果不明且无删除器时必须明确报警且不改行。
func TestPER0056ScheduledDeletingAlert(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.db.HcmPerSecret.UpdateOneID(f.ref.ID).SetEraseState("DELETING").SetEraseEpoch(1).ClearCipher().
		SetObjectKey("synthetic-external").ExecX(f.ctx)
	f.db.HcmPerRetention.Update().Where(u.SecretID(f.ref.ID)).SetState("CLOSED").SetClosedAt(time.Now().UTC()).ExecX(f.ctx)
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt, Journal: f.journal}); !errors.Is(err, ErrPurgeStorage) {
		t.Fatalf("删除中无删除器未明确报警：%v", err)
	}
	if row := f.row56(); row.EraseState != "DELETING" || row.ObjectKey == nil {
		t.Fatal("删除中行被无删除器任务改动")
	}
}

// badReceipt56 只在最终清除阶段返回损坏的进度或缺失的回执。
type badReceipt56 struct {
	*journal56        // 封闭阶段使用正常副本
	mode       string // 故障类型
}

// Append 模拟副本声称写入成功但不能证明已连续收到本次清除。
func (j badReceipt56) Append(ctx context.Context, tx *ent.Tx, event data.PurgeEvent) (int64, error) {
	if event.Stage == "PURGED" && j.mode == "missing" {
		j.latest++
		return j.latest, nil
	}
	n, err := j.journal56.Append(ctx, tx, event)
	// 将回执与独立水位分开控制，覆盖不同的进度异常。
	if event.Stage == "PURGED" {
		switch j.mode {
		case "stale":
			return n - 1, nil
		case "ahead":
			return n + 1, nil
		case "gap":
			j.latest++
			return n + 1, nil
		}
	}
	return n, err
}

// TestPER0056ScheduledInvalidReceipt 回执缺失、落后、超前或断档不能提交删除或计入成功。
func TestPER0056ScheduledInvalidReceipt(t *testing.T) {
	for _, mode := range []string{"missing", "stale", "ahead", "gap"} {
		t.Run(mode, func(t *testing.T) {
			f := dueFacts56(t)
			f.write56(t)
			journal := badReceipt56{newJournal56(1), mode}
			done, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt, Journal: journal})
			row := f.row56()
			if done != 0 || !errors.Is(err, data.ErrPurgePending) || row.Cipher == nil || row.EraseState != "SEALED" {
				t.Fatalf("无有效清除回执仍完成 %d %v %s", done, err, row.EraseState)
			}
		})
	}
}

// TestPER0056ScheduledClosedReady 已全撤用整件在后续复核满足清除条件后仍能进入封底流程。
func TestPER0056ScheduledClosedReady(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	old := f.db.HcmPerRetention.Query().Where(u.SecretID(f.ref.ID)).OnlyX(f.ctx)
	old.Update().SetState("CLOSED").SetClosedAt(purgeDueLast).AddVersion(1).ExecX(f.ctx)
	key := per.PurgeKey{Tenant: 1, ID: f.ref.ID, UID: f.ref.UID, Item: f.ref.Item}
	f.journal.seed(data.PurgeEvent{Key: key, Version: f.ref.Version, Stage: "CLOSED", Revoked: []data.PurgeUse{{Tenant: 1, ID: old.ID, Version: old.Version}}}, 1)
	if done, err := f.runDue56(t); err != nil || done != 1 || f.row56().EraseState != "PURGED" {
		t.Fatalf("已无开放用途的可清件遗漏 %d %v %s", done, err, f.row56().EraseState)
	}
	f.assertPurged56(t)
}

// TestPER0056ScheduledArchiveIdentity 旧迁出件按真实资料号排除，不能使用映射表自身行号。
func TestPER0056ScheduledArchiveIdentity(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.db.HcmPerSecret.UpdateOneID(f.ref.ID).SetEraseState("SEALED").SetEraseEpoch(1).ExecX(f.ctx)
	f.db.HcmPerRetention.Update().Where(u.SecretID(f.ref.ID)).SetState("CLOSED").SetClosedAt(purgeDueLast).ExecX(f.ctx)
	f.db.HcmPerArchiveMap.Create().SetID(f.ref.ID + 10).SetTenantID(1).SetObjectKind("FILE").SetRowID(20).SetEdition(1).
		SetFieldCode("ASSET").SetOriginalDigest(digest56("archive")).SetProofRef("archive-proof").SetState("MOVED").SetCommandID(1).
		SetSecretID(f.ref.ID).ExecX(f.ctx)
	if n, err := f.runDue56(t); err != nil || n != 0 || f.row56().Cipher == nil {
		t.Fatal("错误领取旧迁出原件", n, err)
	}
}

// TestPER0056ScheduledMixedCopy 已过自身期限的独立拆件不属于旧系统迁出件。
func TestPER0056ScheduledMixedCopy(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.db.HcmPerArchiveMap.Create().SetTenantID(1).SetObjectKind("MIXED").SetRowID(f.ref.ID + 10).SetEdition(1).
		SetFieldCode("ASSET.2").SetOriginalDigest(digest56("mixed")).SetProofRef("split-proof").SetState("MOVED").SetCommandID(f.cmd).
		SetSecretID(f.ref.ID).ExecX(f.ctx)
	if n, err := f.runDue56(t); err != nil || n != 1 {
		t.Fatal("拆件被误认作迁出件", n, err)
	}
	f.assertPurged56(t)
}

// TestPER0056ScheduledAppliedEntry 正式入职单仅回填人员号，锁内还须沿原修订复核唯一工作和实际执行。
func TestPER0056ScheduledAppliedEntry(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	doc := f.db.HcmPerDocket.Query().OnlyX(f.ctx)
	doc.Update().ClearEmploymentID().SetStage("APPLIED").ExecX(f.ctx)
	f.db.HcmPerRetention.Update().ClearEmploymentID().ExecX(f.ctx)
	if n, err := f.runDue56(t); err != nil || n != 0 || f.row56().EraseState != "OPEN" {
		t.Fatal("无入职执行证明仍清除", n, err)
	}
	// 补上同一修订的已执行凭据后，沿已确认离职的原期限清除。
	f.db.HcmExecution.Create().SetTenantID(1).SetBookID(2).SetRevisionID(doc.RevisionID).SetInitiatorBindingID(9).SetOwnerMemberID(3).
		SetInstructionKey("entry").SetExecutorKey("synthetic").SetHandlerCode("PER_ENTRY").SetEffectKey("entry").SetInputDigest(digest56("entry")).
		SetDueAt(purgeDueLast).SetState("APPLIED").SetFinishedAt(purgeDueLast).SetReceiptKey("entry-receipt").SetResultRef("result").ExecX(f.ctx)
	if n, err := f.runDue56(t); err != nil || n != 1 {
		t.Fatal("未按已核入职原修订关联工作", n, err)
	}
	f.assertPurged56(t)
}

// TestPER0056MissingInventory 正常水位不能替代逐件盘点。
func TestPER0056MissingInventory(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	journal := struct{ data.PurgeJournal }{f.journal}
	n, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt, Journal: journal})
	if n != 0 || !errors.Is(err, data.ErrPurgePending) || f.row56().Cipher == nil || f.journal.stageCount("PURGED") != 0 {
		t.Fatal("无盘点凭据仍清除或未告警", n, err)
	}
}

// TestPER0056PartialInventory 缺单一暂存去向，即使其他位置齐全也必须停删。
func TestPER0056PartialInventory(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.journal.Missing = per.TemporaryUpload
	if n, err := f.runDue56(t); n != 0 || !errors.Is(err, data.ErrPurgePending) || f.row56().Cipher == nil || f.journal.appends != 0 {
		t.Fatal("盘点缺项仍清除", n, err)
	}
}

// TestPER0056MissingPrior 已关闭用途在副本没有历史撤权时不得封底。
func TestPER0056MissingPrior(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.db.HcmPerRetention.Update().Where(u.SecretID(f.ref.ID)).SetState("CLOSED").SetClosedAt(purgeDueLast).AddVersion(1).ExecX(f.ctx)
	if n, err := f.runDue56(t); n != 0 || !errors.Is(err, data.ErrPurgePending) || f.row56().Cipher == nil || f.journal.appends != 0 {
		t.Fatal("缺历史撤权仍封底", n, err)
	}
}

// TestPER0056DispatchAtLock 调度开始时有权，前序清除结束后已经过期，不能继续取旧时点派单。
func TestPER0056DispatchAtLock(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.addMixed56(t)
	f.grantLeader56(t)
	f.db.HcmDirectGrant.Update().SetValidUntil(purgeDueAt.Add(time.Second)).ExecX(f.ctx)
	deps := DuePurgeDeps{At: purgeDueAt, Journal: f.journal, dispatchNow: func() time.Time { return purgeDueAt.Add(2 * time.Second) }}
	if n, err := RunDuePurgesWith(f.ctx, f.db, f.keys, deps); n != 0 || err == nil || f.db.HcmPerDelivery.Query().ExistX(f.ctx) {
		t.Fatal("派单时已过授权截止", n, err)
	}
}

// TestPER0056MixedOrigin 两份用途均到期也不能替别的登记人或原单授权清除。
func TestPER0056MixedOrigin(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	f.db.HcmPerRetention.Create().SetTenantID(1).SetBookID(2).SetSecretID(f.ref.ID).SetScopeKey("asset-second").
		SetFromAt(purgeDueLast).SetState("OPEN").SetSubjectKey("subject").SetCompanyKey("synthetic").SetCaseID(4).SetEmploymentID(31).ExecX(f.ctx)
	// 原件登记人不同，现有用途均不能证明其到期。
	f.row56().Update().SetPersonID(99).ExecX(f.ctx)
	f.originPending56(t)
	f.row56().Update().SetPersonID(11).SetCaseID(6).ExecX(f.ctx)
	f.originPending56(t)
	f.row56().Update().SetCaseID(4).ExecX(f.ctx)
	if n, err := f.runDue56(t); err != nil || n != 1 {
		t.Fatal("完整原件未清除", n, err)
	}
	f.assertPurgedUses56(t, 2)
}

// originPending56 归属不明不得封底或核销。
func (f *dueFixture56) originPending56(t *testing.T) {
	t.Helper()
	if n, err := f.runDue56(t); n != 0 || !errors.Is(err, data.ErrPurgePending) || f.row56().Cipher == nil || f.journal.stageCount("PURGED") != 0 {
		t.Fatal("错挂原件未停删", n, err)
	}
}

// TestPER0056RetryMissingTrail 旧封底和只有意图的在途记录都不能代替原撤权。
func TestPER0056RetryMissingTrail(t *testing.T) {
	for _, stage := range []string{"SEALED", "DELETING"} {
		t.Run(stage, func(t *testing.T) {
			f := dueFacts56(t)
			f.write56(t)
			row := f.row56()
			change := row.Update().SetEraseState(stage).SetEraseEpoch(1).AddVersion(1)
			if stage == "DELETING" {
				change.ClearCipher().SetObjectKey("synthetic-external").SetVersion(row.Version + 2)
			}
			change.ExecX(f.ctx)
			f.db.HcmPerRetention.Update().Where(u.SecretID(row.ID)).SetState("CLOSED").SetClosedAt(purgeDueLast).AddVersion(1).ExecX(f.ctx)
			f.checkMissingTrail56(t, stage)
		})
	}
}

// checkMissingTrail56 有当前阶段回执但无原撤权时必须保留载体定位。
func (f *dueFixture56) checkMissingTrail56(t *testing.T, stage string) {
	row := f.row56()
	key := per.PurgeKey{Tenant: 1, ID: row.ID, UID: row.UID, Item: row.Item, Epoch: 1}
	f.journal.seed(data.PurgeEvent{Key: key, Version: row.Version, Stage: stage}, 1)
	storage := &storage56{}
	n, err := RunDuePurgesWith(f.ctx, f.db, f.keys, DuePurgeDeps{At: purgeDueAt, Journal: f.journal, Objects: storage, WithLock: storage.lock})
	after := f.row56()
	if n != 0 || !errors.Is(err, data.ErrPurgePending) || after.EraseState != stage || after.ObjectKey == nil && after.Cipher == nil || f.journal.stageCount("PURGED") != 0 {
		t.Fatal("缺旧凭据仍核销", n, err)
	}
}

// TestPER0056PriorOrder 不能用封底之后才出现的撤权解释更早的封底。
func TestPER0056PriorOrder(t *testing.T) {
	c := recleanReady56(t)
	p := c.proof
	p.Prior = p.Seal.Revoked
	p.Seal.Revoked = nil
	key := p.Seal.Key
	key.Epoch = 0
	// 证明内容正确，但撤权实际晚于封底及清除。
	c.journal.seed(data.PurgeEvent{Key: key, Version: p.Seal.Version - 1, Stage: "CLOSED", Revoked: p.Prior}, 9)
	c.journal.seed(p.Seal, 7)
	c.journal.seed(p.Receipt, 8)
	job := PersonnelReclean{DB: c.f.db, Keys: c.f.keys, At: purgeDueAt, Proof: p, Journal: c.journal, Gate: c.gate}
	if err := job.Run(c.f.ctx); !errors.Is(err, data.ErrPurgePending) || c.f.row56().EraseState != "OPEN" {
		t.Fatal("倒序撤权仍复清", err)
	}
}

// deleting56 先按真实仓储封底、撤权、登记意图，再模拟发送后失联。
func (f *dueFixture56) deleting56(t *testing.T) {
	t.Helper()
	f.db.HcmPerSecret.UpdateOneID(f.ref.ID).ClearCipher().SetObjectKey("synthetic-external").ExecX(f.ctx)
	storage := &storage56{}
	repo := data.PurgeAssemblyWithOptions(data.PurgeAssemblyOptions{DB: f.db, Keys: f.keys, Tenant: 1, At: purgeDueAt, Journal: f.journal, AllowObjects: true})
	repo.WithLock = storage.lock
	key, err := repo.Seal(f.ctx, f.ref)
	if err != nil || key.Epoch != 1 {
		t.Fatal("封底失败", err)
	}
	// 使用与调度相同的外置对象锁。
	err = storage.lock(f.ctx, key, func(ctx context.Context) error {
		order, err := repo.Prepare(ctx, key)
		if err != nil || order.Action != per.PurgeSend {
			return data.ErrPurgePending
		}
		return repo.BeforeSend(ctx, order)
	})
	if err != nil {
		t.Fatal("登记意图失败", err)
	}
}
