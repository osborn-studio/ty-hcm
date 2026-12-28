// 使用真实用途行、暂缓行及密文检查封闭后的重判、交错和重放。
package data

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/testdata/purgefixture"
	"sync"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0056Blocked 暂缓、清单缺项、清除回执写入失败均不得重开旧读。
func TestPER0056Blocked(t *testing.T) {
	f := fixture56(t)
	key := f.seal(t)
	id := f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx).ID
	h := f.hold(id, 7)
	f.paused(t, key)
	h.Update().SetEndedAt(time.Now().UTC()).ExecX(f.ctx)
	// 用途全部已结束也不能在水位不明时擦除。
	f.scope.Verified = false
	f.paused(t, key)
	f.scope.Verified = true
	f.fail = "PURGED"
	f.paused(t, key)
	f.fail = ""
	f.finishInline(t, key, f.row())
}

// hold 同一用途可有多个独立阻碍。
func (f *trial56) hold(id, n int64) *ent.HcmPerHold {
	return f.repo.Store.DB.HcmPerHold.Create().SetTenantID(1).SetRetentionID(id).SetFollowupID(n).SetReasonCode("SYNTHETIC").SaveX(f.ctx)
}

// paused 回滚或暂缓期间载体仍在，不能按最新行版本读取。
func (f *trial56) paused(t *testing.T, key per.PurgeKey) {
	if _, err := f.repo.Prepare(f.ctx, key); err == nil || !f.hasCipher() || f.row().EraseState != "SEALED" {
		t.Fatal("受阻未停删")
	}
	q := f.q
	q.Ref = reference(f.row())
	denied19(t, f.ctx, f.repo.Store, q)
}

// TestPER0056Mixed 未保全的混件关闭整件使用权，不能删除或恢复读取。
func TestPER0056Mixed(t *testing.T) {
	f := fixture56(t)
	other := f.second(t)
	f.scope.Mixed = true
	key, err := f.repo.Seal(f.ctx, f.q.Ref)
	if err != nil || key.Epoch != 0 || !f.hasCipher() {
		t.Fatal("混件未保全即清除")
	}
	denied19(t, f.ctx, f.repo.Store, f.q)
	denied19(t, f.ctx, f.repo.Store, other)
	// 重试未能拆分时不能重复关闭或重复告警。
	f.fail = "MIXED"
	if _, err = f.repo.Seal(f.ctx, f.q.Ref); err != nil {
		t.Fatal("重复记混件告警")
	}
	f.scope.Preserved = true
	f.keep = 0
	f.seal(t)
}

// TestPER0056MultipleHolds 旧暂缓已结清不代表新暂缓也已解除。
func TestPER0056MultipleHolds(t *testing.T) {
	f := fixture56(t)
	id := f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx).ID
	old := f.hold(id, 3)
	next := f.hold(id, 4)
	old.Update().SetEndedAt(time.Now().UTC()).ExecX(f.ctx)
	key, err := f.repo.Seal(f.ctx, f.q.Ref)
	if err != nil || key.Epoch != 0 {
		t.Fatal("漏核未结暂缓")
	}
	denied19(t, f.ctx, f.repo.Store, f.q)
	next.Update().SetEndedAt(time.Now().UTC()).ExecX(f.ctx)
	f.seal(t)
}

// TestPER0056Missing 依赖缺失、错版或无适用资料时不得撤销其他用途。
func TestPER0056Missing(t *testing.T) {
	f := fixture56(t)
	missing := []PurgeRepo{f.repo, f.repo, f.repo}
	missing[0].Clock = nil
	missing[1].Guard = nil
	missing[2].Record = nil
	for _, r := range missing {
		if _, err := r.Seal(f.ctx, f.q.Ref); err == nil {
			t.Fatal("依赖缺失时放行")
		}
	}
	f.missingAuthority(t)
}

// missingAuthority 错版和不适用的内容均拒绝。
func (f *trial56) missingAuthority(t *testing.T) {
	f.miss = true
	f.notSealed(t)
	f.miss = false
	f.scope.Certificate = false
	f.notSealed(t)
	f.scope.Certificate = true
	f.fail = "SEALED"
	f.notSealed(t)
}

// notSealed 复核失败须完整回滚用途关闭和代次。
func (f *trial56) notSealed(t *testing.T) {
	if _, err := f.repo.Seal(f.ctx, f.q.Ref); err == nil || f.row().EraseEpoch != 0 {
		t.Fatal("无依据仍封闭")
	}
	if f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx).ClosedAt != nil {
		t.Fatal("失败残留半份撤用")
	}
}

// external 在库内改成合成外置定位，不能依此直接访问文件。
func (f *trial56) external(t *testing.T) per.PurgeKey {
	var lock sync.Mutex
	f.repo.WithLock = func(ctx context.Context, _ per.PurgeKey, run func(context.Context) error) error {
		lock.Lock()
		defer lock.Unlock()
		return run(ctx)
	}
	f.scope.Size = uint64(len(*f.row().Cipher))
	f.row().Update().ClearCipher().SetObjectKey(rand.Text()).ExecX(f.ctx)
	return f.seal(t)
}

// TestPER0056Intent 首次登记后遇未知结果，后续只能查询同一不可变对象。
func TestPER0056Intent(t *testing.T) {
	f := fixture56(t)
	key := f.external(t)
	one, err := f.repo.Prepare(f.ctx, key)
	if err != nil || one.Action != per.PurgeSend || f.row().EraseState != "DELETING" {
		t.Fatal("外删意图未提交")
	}
	if f.repo.BeforeSend(f.ctx, one) != nil {
		t.Fatal("发送前复核失败")
	}
	// 仅知道结果未明，不能接受为已删。
	if f.repo.Confirm(f.ctx, one, per.PurgeUnknown) == nil {
		t.Fatal("失联误作已删")
	}
	next, err := f.repo.Prepare(f.ctx, key)
	if err != nil || next.Action != per.PurgeCheck || next.Version != one.Version || next.Object != one.Object {
		t.Fatal("未知结果重复发送")
	}
	f.checkReceipt(t, next)
}

// checkReceipt 回执写入失败只可按同版补记，重复执行不重复升版。
func (f *trial56) checkReceipt(t *testing.T, next per.PurgeOrder) {
	f.fail = "PURGED"
	if f.repo.Confirm(f.ctx, next, per.PurgeAbsent) == nil || f.row().ObjectKey == nil {
		t.Fatal("已删但回填失败丢失定位")
	}
	f.fail = ""
	if f.repo.Confirm(f.ctx, next, per.PurgeAbsent) != nil {
		t.Fatal("同版回执未补记")
	}
	row := f.row()
	if row.ObjectKey != nil || row.PurgedAt == nil || row.EraseState != "PURGED" {
		t.Fatal("清除后仍有对象")
	}
	// 重试已清除代次不再写入回执。
	order, err := f.repo.Prepare(f.ctx, next.Key)
	if err != nil || order.Action != per.PurgeDone || f.row().Version != row.Version {
		t.Fatal("重复确认升版")
	}
}

// TestPER0056Rejected 仅有旧请求已明确封止的证明才允许回封重判，迟到回执不能核销新请求。
func TestPER0056Rejected(t *testing.T) {
	f := fixture56(t)
	key := f.external(t)
	one, err := f.repo.Prepare(f.ctx, key)
	if err != nil || f.repo.Confirm(f.ctx, one, per.PurgeRefused) != nil || f.row().EraseState != "SEALED" {
		t.Fatal("拒绝未回封")
	}
	next, err := f.repo.Prepare(f.ctx, key)
	if err != nil || next.Action != per.PurgeSend || next.Version <= one.Version {
		t.Fatal("原请求未封止")
	}
	if f.repo.Confirm(f.ctx, one, per.PurgeAbsent) == nil || f.row().ObjectKey == nil {
		t.Fatal("迟到回执误消新意图")
	}
	// 发送前的最新水位复核不能省略。
	f.scope.Verified = false
	if f.repo.BeforeSend(f.ctx, next) == nil {
		t.Fatal("水位失效仍外删")
	}
}

// batchJournal56 检查事件副本单批不超过固定大小，并记录已接收批次。
type batchJournal56 struct {
	purgefixture.Inventory              // 逐件合成盘点
	mu                     sync.Mutex   // 保护批次记录
	latest                 int64        // 当前水位
	events                 []PurgeEvent // 已接收事件
}

// Current 返回连续水位。
func (j *batchJournal56) Current(context.Context, *ent.Tx, int64) (int64, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return max(j.latest, 1), nil
}

// Append 拒绝超过单批上限的事件，并累计水位。
func (j *batchJournal56) Append(_ context.Context, _ *ent.Tx, event PurgeEvent) (int64, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(event.Revoked) > 16 {
		return 0, errors.New("单批过大")
	}
	j.latest++
	j.events = append(j.events, event)
	return j.latest, nil
}

// Confirm 从独立存放的事件返回对应版本或指定水位。
func (j *batchJournal56) Confirm(_ context.Context, _ *ent.Tx, q PurgeReceipt) ([]PurgeEvent, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []PurgeEvent
	for _, v := range j.events {
		if v.Key == q.Key && (q.Version == 0 || v.Version == q.Version) && (q.Stage == "" || v.Stage == q.Stage) && (q.Through == 0 || q.Through == v.Through) {
			out = append(out, v)
		}
	}
	return out, nil
}

// TestPER0056ManyUsesBatch 同一原件超过 16 份用途仍需分批复制撤用清单并完成封闭。
func TestPER0056ManyUsesBatch(t *testing.T) {
	f := fixture56(t)
	const extra = 24
	addManyUses56(t, f, extra)
	journal := &batchJournal56{latest: 1}
	f.repo.Journal = journal
	f.repo.Record = purgeRecordWith(journal)
	key, err := f.repo.Seal(f.ctx, f.q.Ref)
	if err != nil || key.Epoch != 1 || !f.hasCipher() {
		t.Fatal("多份用途无法封闭", key, err)
	}
	assertManyUses56(t, f, journal, extra)
}

// addManyUses56 在同一合成原件上追加独立用途，覆盖超过单批上限的边界。
func addManyUses56(t *testing.T, f *trial56, extra int) {
	t.Helper()
	db, ctx := f.repo.Store.DB, f.ctx
	for i := 0; i < extra; i++ {
		tx, err := db.Tx(ctx)
		if err != nil {
			t.Fatal(err)
		}
		// 每份用途使用独立用途键，不能互相覆盖。
		use := use19()
		use.Scope = fmt.Sprintf("case/4/many-%d", i)
		if err := use.retain(ctx, tx, f.q.Ref.ID, time.Now().UTC()); err != nil || tx.Commit() != nil {
			t.Fatal("登记额外用途失败", i, err)
		}
	}
}

// assertManyUses56 断言撤用清单已分批复制且原用途全部关闭。
func assertManyUses56(t *testing.T, f *trial56, journal *batchJournal56, extra int) {
	t.Helper()
	total, batches := 0, 0
	for _, event := range journal.events {
		if event.Stage == "SEALED" {
			batches++
			total += len(event.Revoked)
		}
	}
	if batches < 2 || total != extra+1 {
		t.Fatalf("撤用清单未分批复制：batches=%d total=%d", batches, total)
	}
	// 事件复制完成后不得残留开放用途。
	if n := f.repo.Store.DB.HcmPerRetention.Query().Where(u.SecretID(f.q.Ref.ID), u.State("OPEN")).CountX(f.ctx); n != 0 {
		t.Fatalf("仍有未关闭用途 %d", n)
	}
}

// duplicateBatch56 保持水位递增，但把第一批内容重复存入第二批。
type duplicateBatch56 struct{ *batchJournal56 }

// Append 故意错存撤权清单，不能用同版旧回执完成新批。
func (j duplicateBatch56) Append(ctx context.Context, tx *ent.Tx, e PurgeEvent) (int64, error) {
	if len(j.events) > 0 {
		e.Revoked = j.events[0].Revoked
	}
	return j.batchJournal56.Append(ctx, tx, e)
}

// TestPER0056DuplicatedBatch 同版多批的第二批内容错误必须回滚本地撤权。
func TestPER0056DuplicatedBatch(t *testing.T) {
	f := fixture56(t)
	addManyUses56(t, f, 24)
	j := duplicateBatch56{&batchJournal56{latest: 1}}
	f.repo.Journal = j
	f.repo.Record = purgeRecordWith(j)
	_, err := f.repo.Seal(f.ctx, f.q.Ref)
	if !errors.Is(err, ErrPurgePending) || f.row().EraseState != "OPEN" || f.repo.Store.DB.HcmPerRetention.Query().Where(u.State("OPEN")).CountX(f.ctx) != 25 {
		t.Fatal("重复批仍封底或丢失用途", err)
	}
}
