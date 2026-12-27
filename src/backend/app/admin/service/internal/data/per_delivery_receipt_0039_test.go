// 本地假接收端持有独立于本地事务的逐项结果，验证发送成功但本地未提交的恢复。
package data

import (
	"errors"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// localReceiver 严格按原指令核实，禁止第二次执行同一笔业务。
type localReceiver struct {
	sent   int                   // 实际外发次数
	checks int                   // 原键查询次数
	line   perstore.DeliveryLine // 唯一已收指令
}

// respond 发送时产生独立结果，查询时只读原结果。
func (r *localReceiver) respond(t *testing.T, l DeliveryLease) DeliveryAnswer {
	t.Helper()
	switch l.Action {
	case "SEND":
		r.sent++
		r.line = l.Line
	// 查询不会执行第二次业务。
	case "CHECK":
		if r.line != l.Line {
			t.Fatal("查询换原指令")
		}
		r.checks++
	default:
		t.Fatal("暂停后访问下游")
	}
	return deliveryAnswer(l, "CLOSED")
}

// deliveryAnswer 构造已按受信来源核实的逐项回执。
func deliveryAnswer(l DeliveryLease, result string) DeliveryAnswer {
	return DeliveryAnswer{At: l.Until.Add(-time.Second), Actor: dailyRequest().Actor, Authorized: true, Trusted: true,
		Receipt: perstore.DeliveryReceipt{Line: l.Line, Attempt: l.Attempt, Result: result, Key: "row-1", Ref: "signed-1"}}
}

// answerDelivery 模拟回包独立事务。
func answerDelivery(t *testing.T, c *ent.Client, l DeliveryLease, a DeliveryAnswer) DeliveryResult {
	t.Helper()
	var out DeliveryResult
	if err := staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		var err error
		out, err = ApplyDeliveryReceipt(viewer.NewSystemViewerContext(t.Context()), tx, l, a)
		return err
	}); err != nil {
		t.Fatal("回执事务", err)
	}
	return out
}

// assertAction 未核实本日结清之前不可启动清除复核。
func assertAction(t *testing.T, r DeliveryResult, action string, recheck bool) {
	t.Helper()
	if r.Action != action || r.Recheck != recheck {
		t.Fatal("回执结论不符", r, action, recheck)
	}
}

// TestPER0039Retry 超时只查，必须双重核实未收到且尝试已关闭才能同键重投。
func TestPER0039Retry(t *testing.T) {
	c := followupDatabase(t)
	q := deliveryClaim(t, c)
	send := mustClaim(t, c, q, "SEND")
	assertAction(t, answerDelivery(t, c, send, deliveryAnswer(send, "TIMEOUT")), "CHECK", false)
	q = nextClaim(q)
	query := mustClaim(t, c, q, "CHECK")
	assertAction(t, answerDelivery(t, c, query, deliveryAnswer(query, "NOT_RECEIVED")), "CHECK", false)
	// 下一次查询核实原尝试已关闭，只重发原指令。
	q = nextClaim(q)
	query = mustClaim(t, c, q, "CHECK")
	a := deliveryAnswer(query, "NOT_RECEIVED")
	a.Receipt.AttemptClosed = true
	assertAction(t, answerDelivery(t, c, query, a), "RETRY", false)
	retry := mustClaim(t, c, nextClaim(q), "SEND")
	if send.Line != retry.Line || retry.Attempt != 2 {
		t.Fatal("重投换号或未换代")
	}
	assertAction(t, answerDelivery(t, c, send, deliveryAnswer(send, "CLOSED")), "CHECK", false)
}

// failLocal 模拟已发后本地回写最后一步失败。
func failLocal(t *testing.T, c *ent.Client, l DeliveryLease, a DeliveryAnswer) {
	t.Helper()
	stop := errors.New("本地未提交")
	err := staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		if _, e := ApplyDeliveryReceipt(viewer.NewSystemViewerContext(t.Context()), tx, l, a); e != nil {
			return e
		}
		return stop
	})
	if !errors.Is(err, stop) || loadDailyItem(t, c, l.Followup).Status != "PENDING" {
		t.Fatal("本地回滚不完整", err)
	}
}

// TestPER0039Recover 原键回查补整套回执，迟到租约不得办结，重复回执不写第二笔。
func TestPER0039Recover(t *testing.T) {
	c := followupDatabase(t)
	q := deliveryClaim(t, c)
	send := mustClaim(t, c, q, "SEND")
	var remote localReceiver
	first := remote.respond(t, send)
	failLocal(t, c, send, first)
	// 未提交时不能立刻重发，旧租约过期也不能提交旧回包。
	first.At = send.Until
	assertAction(t, answerDelivery(t, c, send, first), "CHECK", false)
	query := mustClaim(t, c, nextClaim(q), "CHECK")
	ack := remote.respond(t, query)
	assertAction(t, answerDelivery(t, c, query, ack), "CLOSED", true)
	assertAction(t, answerDelivery(t, c, send, first), "REPLAY", false)
	if remote.sent != 1 || remote.checks != 1 {
		t.Fatal("重复执行下游")
	}
	assertConfirmed(t, c, send, "CLOSED")
}

// assertConfirmed 工作交接与逐项回执相同，结清范围取真实结果。
func assertConfirmed(t *testing.T, c *ent.Client, l DeliveryLease, status string) {
	t.Helper()
	f := loadDailyItem(t, c, l.Followup)
	h, err := c.HcmPerHandoff.Get(t.Context(), *f.HandoffID)
	if err != nil || h.State != "CONFIRMED" || h.ReceiptRef == nil || *h.ReceiptRef != "signed-1" {
		t.Fatal("缺真实工作回执", err)
	}
	if f.Status != status || (f.ClosedAt != nil) != (status == "CLOSED") {
		t.Fatal("错误的结清范围", f.Status)
	}
	// 逐日依据加原回执，重复回包不增证据。
	n, err := c.HcmPerEvidence.Query().Count(t.Context())
	if err != nil || n != 2 {
		t.Fatal("回执证据不唯一", n, err)
	}
}

// TestPER0039Rejected 明确拒收不结清，另版接续后旧回执也不解除暂缓。
func TestPER0039Rejected(t *testing.T) {
	c := followupDatabase(t)
	q := deliveryClaim(t, c)
	l := mustClaim(t, c, q, "SEND")
	a := deliveryAnswer(l, "REJECTED")
	assertAction(t, answerDelivery(t, c, l, a), "REJECTED", false)
	assertConfirmed(t, c, l, "PENDING")
	f := loadDailyItem(t, c, l.Followup)
	next := mustFollowup(t, c, correction(f, "after-reject"))
	// 旧结果只读，旧键异义和套用到别的事项隔离。
	assertAction(t, answerDelivery(t, c, l, a), "REPLAY", false)
	assertAction(t, answerDelivery(t, c, l, deliveryAnswer(l, "CLOSED")), "MANUAL", false)
	q.Followup = next.ID
	l = mustClaim(t, c, q, "SEND")
	assertAction(t, answerDelivery(t, c, l, deliveryAnswer(l, "CLOSED")), "MANUAL", false)
	if loadDailyItem(t, c, next.ID).Status != "PENDING" {
		t.Fatal("复用旧回执解除新暂缓")
	}
}
