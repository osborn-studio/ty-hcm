// 合成长期未决用途与已清历史，检查下一轮是否能越过整轮上限。
package service

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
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
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	task := purgeDue{repo: data.PurgeRepo{Store: f.store}}
	if _, err := task.closedPage(ctx, 1, []*ent.HcmPerRetention{{SecretID: f.ref.ID}}, map[int64]bool{}); err == nil {
		t.Fatal("底件读取故障被吞掉")
	}
}
