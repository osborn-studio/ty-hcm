// 调用已合入的逐日跟进与投递仓储，按原指令回查清除依据。
package data

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0055DayReceipt 真库交接领取不能充当结清，确认后重算，回包重放不换结果。
func TestPER0055DayReceipt(t *testing.T) {
	db := followupDatabase(t)
	lease := mustClaim(t, db, deliveryClaim(t, db), "SEND")
	checkReceipt55(t, db, false)
	ack := deliveryAnswer(lease, "CLOSED")
	assertAction(t, answerDelivery(t, db, lease, ack), "CLOSED", true)
	checkReceipt55(t, db, true)
	assertAction(t, answerDelivery(t, db, lease, ack), "REPLAY", false)
	checkReceipt55(t, db, true)
}

// checkReceipt55 持后台任务锁后仅批量读取本次真实跟进和回执。
func checkReceipt55(t *testing.T, db *ent.Client, want bool) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	err := staffTransaction(ctx, db, func(tx *ent.Tx) error {
		task := tx.HcmPerDelivery.Query().OnlyX(ctx)
		if _, e := roles.LockPersonnelJob(ctx, tx, task, nil); e != nil {
			return e
		}
		// 已处理的接收端回执需与本版交接、逐日明细和投递同时吻合。
		facts := retentionBatch{tenant: 1}
		facts.items = tx.HcmPerFollowup.Query().AllX(ctx)
		if e := facts.receipts(ctx, tx); e != nil {
			return e
		}
		if len(facts.items) != 1 || facts.received(facts.items[0]) != want {
			return errSecret
		}
		return nil
	})
	if err != nil {
		t.Fatal("原指令与计期核对不符", err)
	}
}
