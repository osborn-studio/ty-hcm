// 通过原登记、租约回执和多次待核事务查验跨版本业务凭据。
package data

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0039PendingContent 同一个待核键不能在办理时替换已登记的差异、原因或目标。
func TestPER0039PendingContent(t *testing.T) {
	c := followupDatabase(t)
	claim := deliveryClaim(t, c)
	l := mustClaim(t, c, claim, "SEND")
	if err := parkChange(t, c, correction(loadDailyItem(t, c, l.Followup), "first")); err != nil {
		t.Fatal(err)
	}
	assertAction(t, answerDelivery(t, c, l, deliveryAnswer(l, "CLOSED")), "CLOSED", false)
	// 办理时间和当前前件版本按核清结果更新，原始业务内容仍需匹配。
	first := loadDailyItem(t, c, l.Followup)
	verifyPendingContent(t, c, first)
	q := correction(first, "first")
	q.At = q.At.AddDate(0, 0, 1)
	checkLink(t, c, first, mustFollowup(t, c, q))
}

// verifyPendingContent 三次冲突均不得留下后继或答复。
func verifyPendingContent(t *testing.T, c *ent.Client, first *ent.HcmPerFollowup) {
	t.Helper()
	for _, field := range []string{"difference", "proof", "target"} {
		q := correction(first, "first")
		switch field {
		case "difference":
			q.Change.Difference = "other-diff"
		case "proof":
			q.Proof = "other-proof"
		case "target":
			q.Target = "other-target"
		}
		// 每次尝试独立提交，避免前一次回滚掩盖误写。
		if _, err := registerDays(t.Context(), c, q); !errors.Is(err, roles.ErrConflict) {
			t.Fatal("待核键被换义", field, err)
		}
	}
	if c.HcmPerDelivery.Query().CountX(t.Context()) != 1 || c.HcmPerEvidence.Query().Where(hcmperevidence.ReplyToNotNil()).ExistX(t.Context()) {
		t.Fatal("冲突后待核事项已答复或已交接")
	}
}

// TestPER0039PendingHistory 第二版在途时，不能把已办的首笔更正或未答的第二笔重复排队。
func TestPER0039PendingHistory(t *testing.T) {
	c := followupDatabase(t)
	q := deliveryClaim(t, c)
	l := mustClaim(t, c, q, "SEND")
	first := loadDailyItem(t, c, l.Followup)
	for _, key := range []string{"one", "two"} {
		if err := parkChange(t, c, correction(first, key)); err != nil {
			t.Fatal(err)
		}
	}
	// 第一版结清后办第一笔，第二笔仍在原队列等待。
	assertAction(t, answerDelivery(t, c, l, deliveryAnswer(l, "CLOSED")), "CLOSED", false)
	second := mustFollowup(t, c, correction(loadDailyItem(t, c, first.ID), "one"))
	q.Followup = second.ID
	verifyPendingReplay(t, c, mustClaim(t, c, q, "SEND"))
}

// verifyPendingReplay 新前件不能复用已消费的键，原待核重传仍只留一份。
func verifyPendingReplay(t *testing.T, c *ent.Client, l DeliveryLease) {
	t.Helper()
	f := loadDailyItem(t, c, l.Followup)
	if err := parkChange(t, c, correction(f, "one")); !errors.Is(err, roles.ErrConflict) {
		t.Fatal("已办凭据进入新前件待核队列", err)
	}
	q := correction(f, "two")
	q.At = q.At.Add(time.Minute)
	if err := parkChange(t, c, q); err != nil {
		t.Fatal("待核原义重放失败", err)
	}
	if c.HcmPerEvidence.Query().Where(hcmperevidence.ProofKind("PENDING_CHANGE")).CountX(t.Context()) != 2 {
		t.Fatal("同一待核凭据重复进队")
	}
	// 换实际回执后应只收到两份答复。
	a := deliveryAnswer(l, "CLOSED")
	a.Receipt.Key, a.Receipt.Ref = "row-2", "signed-2"
	assertAction(t, answerDelivery(t, c, l, a), "CLOSED", false)
	f = loadDailyItem(t, c, f.ID)
	checkLink(t, c, f, mustFollowup(t, c, correction(f, "two")))
	assertReplies(t, c)
}
