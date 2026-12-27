// 已确认交接须原样保留，其他未命中的更新仍按业务冲突回滚。
package data

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0039ConfirmedSkip 先有真实签收，再尝试回写核验中，不得降版或换回执。
func TestPER0039ConfirmedSkip(t *testing.T) {
	c := followupDatabase(t)
	lease := mustClaim(t, c, deliveryClaim(t, c), "SEND")
	answerDelivery(t, c, lease, deliveryAnswer(lease, "CLOSED"))
	f := loadDailyItem(t, c, lease.Followup)
	before := c.HcmPerHandoff.GetX(t.Context(), *f.HandoffID)
	if err := attemptHandoff(t, c, f); err != nil {
		t.Fatal("重复确认报错", err)
	}
	after := c.HcmPerHandoff.GetX(t.Context(), *f.HandoffID)
	if after.Version != before.Version || after.State != "CONFIRMED" || after.ReceiptRef == nil || *after.ReceiptRef != "signed-1" {
		t.Fatal(after)
	}
	// 不匹配的归属不能借确认状态绕过。
	f.BookID++
	if err := attemptHandoff(t, c, f); !errors.Is(err, roles.ErrConflict) {
		t.Fatal("错误归属未报冲突", err)
	}
}

// attemptHandoff 独立事务模拟投递重查。
func attemptHandoff(t *testing.T, c *ent.Client, f *ent.HcmPerFollowup) error {
	t.Helper()
	return staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		return (lockedDelivery{item: f}).handoff(t.Context(), tx, "CHECKING", "late")
	})
}
