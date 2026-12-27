// 只在本地收取逐项回执和后续凭证，不以受理结果提前结清。
package data

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
)

// parkChange 独立命令保留拟更正日和受理事实。
func parkChange(t *testing.T, c *ent.Client, q FollowupRequest) error {
	t.Helper()
	return staffTransaction(t.Context(), c, func(tx *ent.Tx) error { return ParkDeliveryChange(t.Context(), tx, q) })
}

// TestPER0039Pending 两条待核更正先后提交，不新发也不因原件结清解除暂缓。
func TestPER0039Pending(t *testing.T) {
	c := followupDatabase(t)
	q := deliveryClaim(t, c)
	l := mustClaim(t, c, q, "SEND")
	f := loadDailyItem(t, c, l.Followup)
	for _, key := range []string{"before", "before", "after"} {
		if err := parkChange(t, c, correction(f, key)); err != nil {
			t.Fatal("更正未挂待核", err)
		}
	}
	assertParked(t, c, f)
	assertAction(t, answerDelivery(t, c, l, deliveryAnswer(l, "CLOSED")), "CLOSED", false)
	verifyPendingOrder(t, c, q)
}

// assertParked 同键异义不能用重试掩盖。
func assertParked(t *testing.T, c *ent.Client, f *ent.HcmPerFollowup) {
	t.Helper()
	bad := correction(f, "before")
	bad.Change.Difference = "swapped"
	if err := parkChange(t, c, bad); err == nil {
		t.Fatal("异义更正被接收")
	}
	if n, err := c.HcmPerDelivery.Query().Count(t.Context()); err != nil || n != 1 {
		t.Fatal("提前发送", n, err)
	}
}

// verifyPendingOrder 更正核准后逐一形成后继，不能越过首笔待核。
func verifyPendingOrder(t *testing.T, c *ent.Client, q DeliveryClaim) {
	t.Helper()
	first := loadDailyItem(t, c, q.Followup)
	if _, err := registerDays(t.Context(), c, correction(first, "after")); err == nil {
		t.Fatal("跳过待核第一件")
	}
	second := mustFollowup(t, c, correction(first, "before"))
	q.Followup = second.ID
	l := mustClaim(t, c, q, "SEND")
	a := deliveryAnswer(l, "CLOSED")
	a.Receipt.Key, a.Receipt.Ref = "row-2", "signed-2"
	// 第一笔结清后还有第二笔更正待核。
	assertAction(t, answerDelivery(t, c, l, a), "CLOSED", false)
	second = loadDailyItem(t, c, second.ID)
	third := mustFollowup(t, c, correction(second, "after"))
	checkLink(t, c, second, third)
	assertReplies(t, c)
}

// assertReplies 每一笔请求对应唯一答复。
func assertReplies(t *testing.T, c *ent.Client) {
	t.Helper()
	n, err := c.HcmPerEvidence.Query().Where(hcmperevidence.ReplyToNotNil()).Count(t.Context())
	if err != nil || n != 2 {
		t.Fatal("未逐笔追加办理结论", n, err)
	}
}

// settleDaily 结清凭据独立于已确认交接。
func settleDaily(t *testing.T, c *ent.Client, id DeliveryID, a DeliveryAnswer) DeliveryResult {
	t.Helper()
	var r DeliveryResult
	if err := staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		var err error
		r, err = VerifyDeliverySettlement(viewer.NewSystemViewerContext(t.Context()), tx, id, a)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return r
}

// TestPER0039Accepted 已收未结不再发，独立结清证明只记一次，原确认不改变。
func TestPER0039Accepted(t *testing.T) {
	c := followupDatabase(t)
	q := deliveryClaim(t, c)
	l := mustClaim(t, c, q, "SEND")
	assertAction(t, answerDelivery(t, c, l, deliveryAnswer(l, "ACCEPTED")), "ACCEPTED", false)
	assertConfirmed(t, c, l, "ACCEPTED")
	if _, err := tryClaim(t.Context(), c, nextClaim(q)); err == nil {
		t.Fatal("已收未结重发")
	}
	// 受理中无法按旧版新发更正，结清凭据必须另有明细键。
	a := deliveryAnswer(l, "CLOSED")
	a.Receipt.Key, a.Receipt.Ref = "settled-1", "closed-1"
	assertAction(t, settleDaily(t, c, l.DeliveryID, a), "CLOSED", true)
	assertAction(t, settleDaily(t, c, l.DeliveryID, a), "REPLAY", false)
	checkSettlement(t, c, l)
}

// checkSettlement 受理行与独立结清结论分别保留。
func checkSettlement(t *testing.T, c *ent.Client, l DeliveryLease) {
	t.Helper()
	h, err := c.HcmPerHandoff.Query().Only(t.Context())
	if err != nil || h.ReceiptRef == nil || *h.ReceiptRef != "signed-1" {
		t.Fatal("修改了原交接", err)
	}
	if loadDailyItem(t, c, l.Followup).Status != "CLOSED" {
		t.Fatal("未补记结清")
	}
}

// TestPER0039Mismatch 失权及目标、指令、版次、期间、摘要和受信来源错配均不能办结。
func TestPER0039Mismatch(t *testing.T) {
	c := followupDatabase(t)
	q := deliveryClaim(t, c)
	action := "SEND"
	// 每次核查使用新的租约代。
	for _, change := range deliveryMismatches() {
		l := mustClaim(t, c, q, action)
		a := deliveryAnswer(l, "CLOSED")
		change(&a)
		assertAction(t, answerDelivery(t, c, l, a), "MANUAL", false)
		q, action = nextClaim(q), "CHECK"
	}
	if loadDailyItem(t, c, q.Followup).Status != "PENDING" {
		t.Fatal("错指令结清原件")
	}
}

// deliveryMismatches 每次只改一项，防止多个错误互相遮挡。
func deliveryMismatches() []func(*DeliveryAnswer) {
	return []func(*DeliveryAnswer){
		func(a *DeliveryAnswer) { a.Trusted = false }, func(a *DeliveryAnswer) { a.Authorized = false },
		func(a *DeliveryAnswer) { a.Receipt.Line.Target = "elsewhere" }, func(a *DeliveryAnswer) { a.Receipt.Line.Source = "FR7.999" },
		func(a *DeliveryAnswer) { a.Receipt.Line.Instruction = "PF7.999" }, func(a *DeliveryAnswer) { a.Receipt.Line.Edition++ },
		func(a *DeliveryAnswer) { a.Receipt.Line.Period = "D20280225" }, func(a *DeliveryAnswer) { a.Receipt.Line.Digest = "other" },
		func(a *DeliveryAnswer) { a.Receipt.Key = "" }, func(a *DeliveryAnswer) { a.Receipt.Attempt++ },
	}
}

// TestPER0039SettlementKey 同一接收方不能把独立结清的逐项键套给另一天。
func TestPER0039SettlementKey(t *testing.T) {
	c := followupDatabase(t)
	req := dailyRequest()
	req.Period.Until = "2028-02-26"
	ids, err := registerDays(t.Context(), c, req)
	if err != nil || len(ids) != 2 {
		t.Fatal("缺逐日原件", err)
	}
	dailySettlement(t, c, ids[0], "24")
	dailySettlement(t, c, ids[1], "25")
	// 第二行保留受理未结状态，交人工复核。
	if loadDailyItem(t, c, ids[1]).Status != "ACCEPTED" {
		t.Fatal("复用逐项凭据结清另一日")
	}
}

// dailySettlement 本地假端逐日承接，第二张结清证明误用了前一日的逐项回执键。
func dailySettlement(t *testing.T, c *ent.Client, id int64, day string) {
	t.Helper()
	q := deliveryClaim(t, c)
	q.Followup = id
	l := mustClaim(t, c, q, "SEND")
	a := deliveryAnswer(l, "ACCEPTED")
	a.Receipt.Key, a.Receipt.Ref = "pay-"+day, "accept-"+day
	assertAction(t, answerDelivery(t, c, l, a), "ACCEPTED", false)
	a.Receipt.Result, a.Receipt.Key, a.Receipt.Ref = "CLOSED", "reused", "paid-"+day
	// 先到者结清，后到者停办。
	r := settleDaily(t, c, l.DeliveryID, a)
	if day == "24" {
		assertAction(t, r, "CLOSED", true)
	} else {
		assertAction(t, r, "MANUAL", false)
	}
}
