// 在专库写入逐项拒收和结清回执，验证单发与补差各自的真实依据。
package data

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0038RejectedPaid 拒收不代表已付，纠正后重新单发也只能结清一次。
func TestPER0038RejectedPaid(t *testing.T) {
	c, q := followupDatabase(t), dailyRequest()
	q.Source.Kind = "PAID"
	first := mustFollowup(t, c, q)
	claim := DeliveryClaim{DeliveryID: DeliveryID{Tenant: first.TenantID, Book: first.BookID, Followup: first.ID},
		At: q.At, Until: q.At.Add(time.Minute), Authorized: true, CanQuery: true, Deduplicates: true}
	l := mustClaim(t, c, claim, "SEND")
	assertAction(t, answerDelivery(t, c, l, deliveryAnswer(l, "REJECTED")), "REJECTED", false)
	first = loadDailyItem(t, c, first.ID)
	// 以拒收原件发起补差必须回滚，原行仍是当前未结项。
	change := correction(first, "corrected")
	change.Source.Kind, change.Change.PaidBasis = "PAID", *first.HandoffID
	requirePaidConflict(t, c, change)
	if f := loadDailyItem(t, c, first.ID); f.Status != "PENDING" || f.SupersededAt != nil {
		t.Fatal("拒收后原行被结清或替代")
	}
	verifyPaidSuccessor(t, c, claim, change)
}

// requirePaidConflict 排除数据库保护失败或其他错误造成的假阳性。
func requirePaidConflict(t *testing.T, c *ent.Client, q FollowupRequest) {
	t.Helper()
	if _, err := registerDays(t.Context(), c, q); !errors.Is(err, roles.ErrConflict) {
		t.Fatal("没有按单发结清依据拒绝更正", err)
	}
}

// verifyPaidSuccessor 新版仍是单发，确认已结清后才能建立补差。
func verifyPaidSuccessor(t *testing.T, c *ent.Client, claim DeliveryClaim, change FollowupRequest) {
	t.Helper()
	change.Change.PaidBasis = 0
	next := mustFollowup(t, c, change)
	h := c.HcmPerHandoff.GetX(t.Context(), *next.HandoffID)
	if h.Kind != "PAID" || h.PaidBasisID != nil || h.PriorID == nil {
		t.Fatal("拒收后的接续不是原单发")
	}
	// 真实结清后禁止再单发，仅接受指向新版的补差。
	claim.Followup = next.ID
	l := mustClaim(t, c, nextClaim(claim), "SEND")
	a := deliveryAnswer(l, "CLOSED")
	a.Receipt.Key, a.Receipt.Ref = "corrected-row", "corrected-ref"
	assertAction(t, answerDelivery(t, c, l, a), "CLOSED", true)
	q := correction(loadDailyItem(t, c, next.ID), "adjust")
	q.Source.Kind = "PAID"
	requirePaidConflict(t, c, q)
	q.Change.PaidBasis = h.ID
	checkLink(t, c, loadDailyItem(t, c, next.ID), mustFollowup(t, c, q))
}
