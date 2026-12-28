// 0067 查阅和删除必须各有独立、逐件可核的依据。
package server_test

import (
	"bytes"
	"encoding/json"
	"errors"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/service"
	"testing"
	"time"
)

// TestPER0067Audits 同一批正式原件先核看，后终止到期，删除不得新增或篡改原查阅。
func TestPER0067Audits(t *testing.T) {
	c := newCleanup56(t)
	p := applicant67(t, c.x)
	before := c.views67(t)
	day, err := time.Parse(time.DateOnly, c.x.today0037())
	ensure(t, err)
	c.x.choose0037(t, day.AddDate(0, 0, 31).Format(time.DateOnly))
	at := time.Now().Add(time.Duration(c.x.offset.Load())).UTC()
	c.noJournal(t, at)
	// 无副本时拒绝，补入后独立核验原件身份和两次状态转换。
	journal := newJournalServer56()
	c.purgeAudits67(p, journal, at)
	if !bytes.Equal(before, c.views67(t)) {
		t.Fatal("清除改变原查阅审计")
	}
	p.scan("清除运行日志", p.logs.String())
	p.scan("查阅流水", string(before))
	p.database()
}

// views67 以每件原件的真实密文引用匹配既有查阅证据，按主键稳定比较全部字段。
func (c *cleanup56) views67(t *testing.T) []byte {
	rows := c.x.db.Client.HcmPerViewLog.Query().Order(ent.Asc("id")).AllX(c.x.ctx)
	viewed := map[int64]bool{}
	for _, r := range rows {
		if r.TraceKey == "" || r.UserID == 0 || r.Purpose == "" {
			t.Fatal("查阅缺少追踪或授权依据")
		}
		viewed[r.SecretID] = true
	}
	// 从待清原件反查，不能只抽查已有的审计行。
	for _, a := range c.assets {
		if !viewed[a.SecretID] {
			t.Fatal("待清原件没有独立查阅记录")
		}
	}
	raw, err := json.Marshal(rows)
	ensure(t, err)
	return raw
}

// purgeAudits67 复用正式计期和删除流程，按逐件代次核对库外流水。
func (c *cleanup56) purgeAudits67(p *probe67, j *journalServer56, at time.Time) {
	x, t := c.x, p.t
	n, err := service.RunDuePurgesWith(x.ctx, x.db.Client, x.keys, service.DuePurgeDeps{At: at, Journal: j})
	if n == 0 || err != nil && !errors.Is(err, data.ErrPurgePending) {
		t.Fatal("到期清除未执行")
	}
	c.assertPurged(t, j)
	// 同一件只能有一对封闭和清除回执。
	done := map[int64]int{}
	for key, versions := range j.events {
		raw, err := json.Marshal(versions)
		ensure(t, err)
		p.scan("独立删除审计", string(raw))
		if sealedPair67(versions) {
			done[key.ID]++
		}
	}
	for _, a := range c.assets {
		if done[a.SecretID] != 1 {
			t.Fatal("证卡缺少唯一删除依据")
		}
	}
}

// sealedPair67 仅同一对象、同一代次、连续行版且水位递增的两条凭据有效。
func sealedPair67(versions map[int64][]data.PurgeEvent) bool {
	var seal, receipt []data.PurgeEvent
	for _, events := range versions {
		for _, e := range events {
			switch e.Stage {
			case "SEALED":
				seal = append(seal, e)
			case "PURGED":
				receipt = append(receipt, e)
			}
		}
	}
	return len(seal) == 1 && len(receipt) == 1 && seal[0].Key == receipt[0].Key && seal[0].Through > 0 &&
		seal[0].Through < receipt[0].Through && seal[0].Version+1 == receipt[0].Version
}
