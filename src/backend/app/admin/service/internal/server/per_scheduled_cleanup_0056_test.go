// 正式 HTTP 入职、未到岗终止和定时清除闭环：业务事实不手插，证卡载体按期清除。
package server_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	as "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
)

// journalServer56 是定时清除测试的合成连续事件副本，保存水位和回执版本。
type journalServer56 struct {
	mu     sync.Mutex
	latest int64
	events map[per.PurgeKey]map[int64]bool
}

// newJournalServer56 从有效水位开始接收事件。
func newJournalServer56() *journalServer56 {
	return &journalServer56{latest: 1, events: map[per.PurgeKey]map[int64]bool{}}
}

// Current 返回当前连续水位。
func (j *journalServer56) Current(context.Context, *ent.Tx, int64) (int64, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.latest, nil
}

// Append 按对象版本记录已复制事件。
func (j *journalServer56) Append(_ context.Context, _ *ent.Tx, event data.PurgeEvent) (int64, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.events[event.Key] == nil {
		j.events[event.Key] = map[int64]bool{}
	}
	j.events[event.Key][event.Version] = true
	j.latest++
	return j.latest, nil
}

// Confirm 只有已记录版本的回执核对通过。
func (j *journalServer56) Confirm(_ context.Context, _ *ent.Tx, key per.PurgeKey, version int64) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.events[key][version] {
		return data.ErrPurgePending
	}
	return nil
}

// TestPER0056FormalHTTPScheduledCleanup 经 HTTP 正式入职、未到岗终止并推进三十天后清除证卡密文。
func TestPER0056FormalHTTPScheduledCleanup(t *testing.T) {
	x, a := approved0043(t)
	before := x.db.Client.HcmPerAsset.Query().Where(as.CategoryIn("ID_BOTH", "BANK_CARD")).AllX(x.ctx)
	markers := x.db.Client.HcmPerSecret.Query().Where(s.MarkerNotNil()).CountX(x.ctx)
	if len(before) < 2 {
		t.Fatalf("正式入职未产生证卡原件 %d", len(before))
	}
	q := cancel0017(a.ready, "NO_SHOW")
	q["reason"] = "本人已明确告知门店不会来入职"
	out := approvalConfirm(t, a.officer, q)
	if out["execution"] != "TERMINATED" || x.db.Client.HcmPerDocket.GetX(x.ctx, a.docket.ID).Stage != "CANCELLED" {
		t.Fatal("HTTP 未到岗终止未完成")
	}
	// 按正式终止日期推进 31 天，再由定时入口清除。
	day, err := time.Parse(time.DateOnly, x.today0037())
	if err != nil {
		t.Fatal(err)
	}
	x.choose0037(t, day.AddDate(0, 0, 31).Format(time.DateOnly))
	at := time.Now().Add(time.Duration(x.offset.Load())).UTC()
	journal := newJournalServer56()
	done, err := service.RunDuePurgesWith(x.ctx, x.db.Client, x.keys, at, service.DuePurgeDeps{Journal: journal})
	if done == 0 {
		t.Fatalf("正式定时清除未执行：%d %v", done, err)
	}
	// 其他不在证卡清除范围的结构化资料按 B-9 保持待处理告警，不得静默当成功。
	if err != nil && !errors.Is(err, data.ErrPurgePending) {
		t.Fatalf("正式定时清除返回非待处理错误：%v", err)
	}
	db := x.db.Client
	for _, asset := range before {
		purged := db.HcmPerSecret.Query().Where(s.ID(asset.SecretID), s.EraseState("PURGED"), s.PurgedAtNotNil(),
			s.CipherIsNil(), s.ObjectKeyIsNil()).CountX(x.ctx)
		if purged != 1 {
			t.Fatalf("证卡载体未按到期清除：%d", asset.ID)
		}
	}
	if got := db.HcmPerSecret.Query().Where(s.MarkerNotNil()).CountX(x.ctx); markers == 0 || got != markers {
		t.Fatalf("不可逆标记数量改变：%d %d", markers, got)
	}
	if !db.HcmPerDocket.Query().Where().ExistX(x.ctx) || !db.HcmRevision.Query().Where().ExistX(x.ctx) {
		t.Fatal("清除误删原单或修订历史")
	}
	if len(journal.events) == 0 {
		t.Fatal("未生成库外连续事件副本")
	}
}
