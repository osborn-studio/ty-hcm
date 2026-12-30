// P118～120 只在独立一店保留末号，不能通过并发碰运气或人工改审批结论。
package server_test

import (
	"fmt"
	"strings"
	"testing"

	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
)

// roundNumbers 两人都已完成独立核验。仅存量分支保留两份已审批原单。
func roundNumbers(t *testing.T, x *formal0037) {
	old := strings.HasPrefix(roundMode(), "waiting-")
	for i, name := range []string{"合成候号甲", "合成候号乙"} {
		e := browserIssue(t, x, name, i+10)
		if old {
			browserAdvance(t, &e, 3, false)
		} else {
			e2eFillSelf(t, &e)
			e2eVerifyOriginals(t, &e)
		}
	}
	roundLastNumber(t, x, old)
}

// roundLastNumber 复用上轮 Y、Z 的存量条件，提交后必须再由页面发起真正的占号尝试。
func roundLastNumber(t *testing.T, x *formal0037, old bool) {
	db, ctx := x.db.Client, x.ctx
	series := db.HcmPerSeries.Query().OnlyX(ctx)
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer func() { _ = tx.Rollback() }()
	if old {
		holds := tx.HcmPerNumberHold.Query().AllX(ctx)
		if len(holds) != 2 {
			t.Fatal("缺少两张已审批原单的留号记录")
		}
		for _, h := range holds {
			tx.HcmPerNumberHold.UpdateOne(h).SetState("WAITING").AddVersion(1).ExecX(ctx)
		}
	}
	tx.HcmPerCounter.UpdateOneID(series.CounterID).SetNextValue(99999).AddVersion(1).ExecX(ctx)
	tx.HcmPerSeries.UpdateOne(series).SetVerifiedMax(99998).AddVersion(1).ExecX(ctx)
	ensure(t, tx.Commit())
}

// roundFreeze 页面批准后才加锁。只取唯一调薪申请，绝不按全表第一条锁入职单。
func roundFreeze(t *testing.T, x *formal0037) {
	if roundMode() != "freeze" {
		t.Fatal("非调薪锁期分组")
	}
	doc := x.db.Client.HcmPerDocket.Query().Where(docket.Kind("MOVE")).OnlyX(x.ctx)
	a := employmentDate(t, x)
	roundLock = a.lockEnd45(t, fmt.Sprint(doc.CaseID), a.date7(1))
}
