// 正式 HTTP 入职、未到岗终止和定时清除闭环：业务事实不手插，证卡载体按期清除。
package server_test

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
	as "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
)

// journalServer56 是定时清除测试的合成连续事件副本，保存水位和回执版本。
type journalServer56 struct {
	purgefixture.Inventory // 逐件合成盘点
	mu                     sync.Mutex
	latest                 int64
	events                 map[per.PurgeKey]map[int64][]data.PurgeEvent
}

// newJournalServer56 从有效水位开始接收事件。
func newJournalServer56() *journalServer56 {
	return &journalServer56{latest: 1, events: map[per.PurgeKey]map[int64][]data.PurgeEvent{}}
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
		j.events[event.Key] = map[int64][]data.PurgeEvent{}
	}
	j.events[event.Key][event.Version] = append(j.events[event.Key][event.Version], event)
	j.latest++
	return j.latest, nil
}

// Confirm 仅返回相同对象和版本的真实批次。
func (j *journalServer56) Confirm(_ context.Context, _ *ent.Tx, q data.PurgeReceipt) ([]data.PurgeEvent, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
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

// cleanup56 一次经 HTTP 终止的合成入职及清除前证卡快照。
type cleanup56 struct {
	x       *formal0037
	a       *registeredExecution
	assets  []*ent.HcmPerAsset
	markers int
}

// newCleanup56 走完正式入职、通知和未到岗终止，记录待清除证卡。
func newCleanup56(t *testing.T) *cleanup56 {
	t.Helper()
	x, a := approved0043(t)
	assets := x.db.Client.HcmPerAsset.Query().Where(as.CategoryIn("ID_BOTH", "BANK_CARD")).AllX(x.ctx)
	if len(assets) < 2 {
		t.Fatalf("正式入职未产生证卡原件 %d", len(assets))
	}
	// 终止前记录不可逆标记数量，清除不得误删保留标记。
	markers := x.db.Client.HcmPerSecret.Query().Where(s.MarkerNotNil()).CountX(x.ctx)
	q := cancel0017(a.ready, "NO_SHOW")
	q["reason"] = "本人已明确告知门店不会来入职"
	out := approvalConfirm(t, a.officer, q)
	if out["execution"] != "TERMINATED" || x.db.Client.HcmPerDocket.GetX(x.ctx, a.docket.ID).Stage != "CANCELLED" {
		t.Fatal("HTTP 未到岗终止未完成")
	}
	return &cleanup56{x: x, a: a, assets: assets, markers: markers}
}

// TestPER0056FormalHTTPScheduledCleanup 经 HTTP 正式入职、未到岗终止并推进三十天后清除证卡密文。
func TestPER0056FormalHTTPScheduledCleanup(t *testing.T) {
	c := newCleanup56(t)
	day, err := time.Parse(time.DateOnly, c.x.today0037())
	if err != nil {
		t.Fatal(err)
	}
	// 按正式终止日期推进 31 天，再由定时入口清除。
	c.x.choose0037(t, day.AddDate(0, 0, 31).Format(time.DateOnly))
	at := time.Now().Add(time.Duration(c.x.offset.Load())).UTC()
	c.noJournal(t, at)
	journal := newJournalServer56()
	done, err := service.RunDuePurgesWith(c.x.ctx, c.x.db.Client, c.x.keys,
		service.DuePurgeDeps{At: at, Journal: journal})
	if done == 0 {
		t.Fatalf("正式定时清除未执行：%d %v", done, err)
	}
	// 其他不在证卡清除范围的结构化资料按 B-9 保持待处理告警，不得静默当成功。
	if err != nil && !errors.Is(err, data.ErrPurgePending) {
		t.Fatalf("正式定时清除返回非待处理错误：%v", err)
	}
	c.assertPurged(t, journal)
}

// assertPurged 核对证卡载体、不可逆标记和原单历史均符合清除结果。
func (c *cleanup56) assertPurged(t *testing.T, journal *journalServer56) {
	t.Helper()
	db := c.x.db.Client
	// 载体状态与历史归属用数据库条件核对，避免扫描指针误判。
	for _, asset := range c.assets {
		purged := db.HcmPerSecret.Query().Where(s.ID(asset.SecretID), s.EraseState("PURGED"), s.PurgedAtNotNil(),
			s.CipherIsNil(), s.ObjectKeyIsNil()).CountX(c.x.ctx)
		if purged != 1 {
			t.Fatalf("证卡载体未按到期清除：%d", asset.ID)
		}
	}
	// 保留标记与原单、修订历史必须仍在。
	if got := db.HcmPerSecret.Query().Where(s.MarkerNotNil()).CountX(c.x.ctx); c.markers == 0 || got != c.markers {
		t.Fatalf("不可逆标记数量改变：%d %d", c.markers, got)
	}
	if !db.HcmPerDocket.Query().Where().ExistX(c.x.ctx) || !db.HcmRevision.Query().Where().ExistX(c.x.ctx) {
		t.Fatal("清除误删原单或修订历史")
	}
	if len(journal.events) == 0 {
		t.Fatal("未生成库外连续事件副本")
	}
}

// noJournal 缺少独立副本时定时入口应明确报待处理，所有原件保留。
func (c *cleanup56) noJournal(t *testing.T, at time.Time) {
	t.Helper()
	a := c.x
	n, err := service.RunDuePurges(a.ctx, a.db.Client, a.keys, at)
	if n != 0 || !errors.Is(err, data.ErrPurgePending) || a.db.Client.HcmPerSecret.Query().Where(s.PurgedAtNotNil()).ExistX(a.ctx) {
		t.Fatal("未接副本仍清除或漏报警", n, err)
	}
}

// TestPER0056FormalHTTPConfirmedExit 离职确认后仍有七项待核，即使超过六个月且副本正常也不擦除。
func TestPER0056FormalHTTPConfirmedExit(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	a.issue52(t)
	a.grant52(t, a.account, "confirm_exit")
	a.confirm51(t)
	db := a.db.Client
	if db.HcmPerExitCurrent.Query().OnlyX(a.ctx).State != "CONFIRMED" {
		t.Fatal("缺正式离职确认或未结事项")
	}
	a.checkExitItems51(t)
	// 接入连续副本也不能顶替逐项凭证。
	journal := newJournalServer56()
	n, err := service.RunDuePurgesWith(a.ctx, db, a.keys, service.DuePurgeDeps{At: a.last.AddDate(0, 7, 0), Journal: journal})
	if n != 0 || err != nil && !errors.Is(err, data.ErrPurgePending) || len(journal.events) != 0 {
		t.Fatal("未结事项被跳过", n, err)
	}
	a.checkRetained56(t)
}

// checkRetained56 批量核对待核期间的全部原件和工作归属。
func (a *formalExit52) checkRetained56(t *testing.T) {
	t.Helper()
	db := a.db.Client
	var assets []int64
	ensure(t, db.HcmPerAsset.Query().Where(as.CategoryIn("ID_BOTH", "BANK_CARD")).Select(as.FieldSecretID).Scan(a.ctx, &assets))
	if len(assets) < 2 || db.HcmPerSecret.Query().Where(s.IDIn(assets...), s.CipherNotNil(), s.EraseState("OPEN")).CountX(a.ctx) != len(assets) {
		t.Fatal("证卡原件误删")
	}
	if db.HcmPerEmployment.GetX(a.ctx, a.job.ID).PersonID != a.job.PersonID {
		t.Fatal("离职清除改变工作归属")
	}
}
