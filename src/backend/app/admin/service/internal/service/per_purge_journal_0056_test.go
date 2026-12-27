// 库外事件副本未接入、回执缺口或进度不清时不得删除，测试用合成副本与回执。
package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// journal56 是测试用连续事件副本，记录每次事件并核对对象版本。
type journal56 struct {
	mu      sync.Mutex                      // 保护并发测试的连续水位。
	latest  int64                           // 企业最新可信水位。
	fail    bool                            // 模拟副本不可用或进度缺口。
	events  map[per.PurgeKey]map[int64]bool // 已复制事件的对象版本。
	appends int                             // 本次实际复制事件数。
}

// newJournal56 从指定水位开始，初始无事件。
func newJournal56(latest int64) *journal56 {
	return &journal56{latest: latest, events: map[per.PurgeKey]map[int64]bool{}}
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
	byVersion := j.events[event.Key]
	if byVersion == nil {
		byVersion = map[int64]bool{}
		j.events[event.Key] = byVersion
	}
	byVersion[event.Version] = true
	j.latest++
	j.appends++
	return j.latest, nil
}

// Confirm 只有该对象版本已在连续副本中才通过。
func (j *journal56) Confirm(_ context.Context, _ *ent.Tx, key per.PurgeKey, version int64) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.fail || !j.events[key][version] {
		return data.ErrPurgePending
	}
	return nil
}

// TestPER0056ScheduledPending 未接入库外副本时不得清除，返回待处理而非成功。
func TestPER0056ScheduledPending(t *testing.T) {
	f := dueFacts56(t)
	f.write56(t)
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, purgeDueAt, DuePurgeDeps{}); !errors.Is(err, data.ErrPurgePending) {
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
	done, err := RunDuePurgesWith(f.ctx, f.db, f.keys, purgeDueAt, DuePurgeDeps{Journal: journal})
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
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, purgeDueAt, DuePurgeDeps{Journal: journal}); !errors.Is(err, data.ErrPurgePending) || f.row56().Cipher == nil {
		t.Fatalf("副本缺口仍清除或未报待处理：%v", err)
	}
	// 已封闭件重试时版本回执缺失也不得擦除。
	journal = newJournal56(1)
	f.journal = journal
	failSecondSecretUpdate(f)
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, purgeDueAt, DuePurgeDeps{Journal: journal}); err == nil {
		t.Fatal("先建立封闭回执失败")
	}
	journal.events = map[per.PurgeKey]map[int64]bool{}
	if _, err := RunDuePurgesWith(f.ctx, f.db, f.keys, purgeDueAt.Add(time.Second), DuePurgeDeps{Journal: journal}); !errors.Is(err, data.ErrPurgePending) || f.row56().Cipher == nil {
		t.Fatalf("回执缺失仍清除：%v", err)
	}
}
