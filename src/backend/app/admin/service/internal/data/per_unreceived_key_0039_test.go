// 隔离跨日期和跨回执类型误用的未收证明，人工核对前不得重新发送。
package data

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
)

// TestPER0039UnreceivedKey 两日都已关闭各自原尝试，只有首日可以凭这张未收证明重投。
func TestPER0039UnreceivedKey(t *testing.T) {
	c := followupDatabase(t)
	first := deliveryClaim(t, c)
	second := anotherDayClaim(t, c, first)
	checkNotReceived(t, c, first, "RETRY")
	checkNotReceived(t, c, second, "MANUAL")
	if c.HcmPerEvidence.Query().Where(hcmperevidence.ProofKind("NOT_RECEIVED")).CountX(t.Context()) != 1 {
		t.Fatal("未收证明被跨行复用")
	}
	// 首日原键重投后不能用旧未收凭据充当最终结清凭据。
	l := mustClaim(t, c, nextClaim(nextClaim(first)), "SEND")
	assertAction(t, answerDelivery(t, c, l, deliveryAnswer(l, "CLOSED")), "MANUAL", false)
	assertIsolatedReceipt(t, c, first.Followup)
	assertIsolatedReceipt(t, c, second.Followup)
}

// anotherDayClaim 同一接收方、同一来源，仅改变当地覆盖日期。
func anotherDayClaim(t *testing.T, c *ent.Client, claim DeliveryClaim) DeliveryClaim {
	t.Helper()
	q := dailyRequest()
	q.Period.From, q.Period.Until = q.Period.Until, "2028-02-26"
	claim.Followup = mustFollowup(t, c, q).ID
	return claim
}

// checkNotReceived 发送超时后凭原键回查，证明自身与原租约字段完全匹配。
func checkNotReceived(t *testing.T, c *ent.Client, q DeliveryClaim, want string) {
	t.Helper()
	send := mustClaim(t, c, q, "SEND")
	assertAction(t, answerDelivery(t, c, send, deliveryAnswer(send, "TIMEOUT")), "CHECK", false)
	l := mustClaim(t, c, nextClaim(q), "CHECK")
	a := deliveryAnswer(l, "NOT_RECEIVED")
	a.Receipt.AttemptClosed = true
	assertAction(t, answerDelivery(t, c, l, a), want, false)
}

// assertIsolatedReceipt 隔离时投递和工作交接同事务进入人工，未结状态不变。
func assertIsolatedReceipt(t *testing.T, c *ent.Client, id int64) {
	t.Helper()
	f := loadDailyItem(t, c, id)
	d := c.HcmPerDelivery.Query().Where(hcmperdelivery.FollowupID(id)).OnlyX(t.Context())
	h := c.HcmPerHandoff.GetX(t.Context(), *f.HandoffID)
	if d.State != "MANUAL" || h.State != "MANUAL" || f.Status != "PENDING" || d.ReceiptKey != nil {
		t.Fatal("错配凭据未隔离", d.State, h.State, f.Status)
	}
}

// TestPER0039UsedFinalKey 已结行的回执也不能反过来充当另一日重投依据。
func TestPER0039UsedFinalKey(t *testing.T) {
	c := followupDatabase(t)
	first := deliveryClaim(t, c)
	second := anotherDayClaim(t, c, first)
	l := mustClaim(t, c, first, "SEND")
	assertAction(t, answerDelivery(t, c, l, deliveryAnswer(l, "CLOSED")), "CLOSED", true)
	checkNotReceived(t, c, second, "MANUAL")
	assertIsolatedReceipt(t, c, second.Followup)
}
