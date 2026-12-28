// 逐日签收只核对原指令。测试使用 0038 真交接与 0039 真实回执路径，不连接外部系统。
package data

import (
	"context"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// reviewDay65 与受理共用原企业锁，核对不会建立第二条交接。
func reviewDay65(ctx context.Context, c *ent.Client, q FollowupRequest, current string) (PayrollAdoption, error) {
	var got PayrollAdoption
	err := staffTransaction(ctx, c, func(tx *ent.Tx) error {
		if err := lockStaffTenant(ctx, tx, q.Source.TenantID); err != nil {
			return err
		}
		var err error
		got, err = ReviewPayrollDay(ctx, tx, q, current)
		return err
	})
	return got, err
}

// TestPER0065DailyReceipt 已确认承接不同于结清，重签变动只能交给后续核准。
func TestPER0065DailyReceipt(t *testing.T) {
	ctx, c, q := t.Context(), followupDatabase(t), dailyRequest()
	lease := mustClaim(t, c, deliveryClaim(t, c), "SEND")
	if _, err := reviewDay65(ctx, c, q, q.Proof); err == nil {
		t.Fatal("在途当作已收")
	}
	answerDelivery(t, c, lease, deliveryAnswer(lease, "ACCEPTED"))
	got, err := reviewDay65(ctx, c, q, q.Proof)
	if err != nil || got.Changed || got.Closed || got.Followup != lease.Followup {
		t.Fatal("未核原件", err)
	}
	// 同一日的更正只识别差异，不能改变已采用原件。
	later, err := reviewDay65(ctx, c, q, "replacement")
	if err != nil || !later.Changed || later.Closed || later.Handoff != got.Handoff {
		t.Fatal("未区分差异", err)
	}
	if c.HcmPerDelivery.Query().CountX(ctx) != 1 || c.HcmPerHandoff.GetX(ctx, got.Handoff).PayloadRef != q.Proof {
		t.Fatal("覆盖原件")
	}
}

// TestPER0065DailyEvidence 成功投递但拒收、只记状态缺回执实证都不能放行。
func TestPER0065DailyEvidence(t *testing.T) {
	ctx, c, q := t.Context(), followupDatabase(t), dailyRequest()
	lease := mustClaim(t, c, deliveryClaim(t, c), "SEND")
	answerDelivery(t, c, lease, deliveryAnswer(lease, "REJECTED"))
	if _, err := reviewDay65(ctx, c, q, q.Proof); err == nil {
		t.Fatal("把拒收当作采用")
	}
	// 复用 0038 只登记状态、没有真实回执依据的专库场景。
	q.Source.Origin = "line-2"
	f := mustFollowup(t, c, q)
	alreadySettled(t, c, f.ID)
	if _, err := reviewDay65(ctx, c, q, q.Proof); err == nil {
		t.Fatal("未核实真实回执")
	}
}

// TestPER0065DailySettlement 已接受后有另一份结清回执时，同时验证两项依据。
func TestPER0065DailySettlement(t *testing.T) {
	ctx, c, q := t.Context(), followupDatabase(t), dailyRequest()
	l := mustClaim(t, c, deliveryClaim(t, c), "SEND")
	answerDelivery(t, c, l, deliveryAnswer(l, "ACCEPTED"))
	a := deliveryAnswer(l, "CLOSED")
	a.Receipt.Key, a.Receipt.Ref = "settle-2", "settled-2"
	assertAction(t, settleDaily(t, c, l.DeliveryID, a), "CLOSED", true)
	got, err := reviewDay65(ctx, c, q, q.Proof)
	if err != nil || got.Changed || !got.Closed {
		t.Fatal("后续结清证明未核实", err)
	}
}

// TestPER0065DailyMismatch 不因原指令已成功就放过错日、错工作、错证明或缺少实证的记录。
func TestPER0065DailyMismatch(t *testing.T) {
	ctx, c, q := t.Context(), followupDatabase(t), dailyRequest()
	lease := mustClaim(t, c, deliveryClaim(t, c), "SEND")
	answerDelivery(t, c, lease, deliveryAnswer(lease, "CLOSED"))
	got, err := reviewDay65(ctx, c, q, "changed")
	if err != nil || !got.Changed || !got.Closed {
		t.Fatal("结清原件拒绝", err)
	}
	// 任一来源发生变化都要回查，不能复用相同的逐项回执键。
	bad := []FollowupRequest{q, q, q, q, q}
	bad[0].EmploymentID++
	bad[1].Period.From, bad[1].Period.Until = "2028-02-25", "2028-02-26"
	bad[2].Proof = "wrong"
	bad[3].BookID++
	bad[4].Period.Until = "2028-02-26"
	for i, v := range bad {
		if _, err := reviewDay65(ctx, c, v, q.Proof); err == nil {
			t.Fatal("错误来源", i)
		}
	}
}

// TestPER0065DailyCorrection 旧版不能借本次重签复活，核准更正复用第 5 批追加接口。
func TestPER0065DailyCorrection(t *testing.T) {
	ctx, c, q := t.Context(), followupDatabase(t), dailyRequest()
	lease := mustClaim(t, c, deliveryClaim(t, c), "SEND")
	answerDelivery(t, c, lease, deliveryAnswer(lease, "CLOSED"))
	before, err := reviewDay65(ctx, c, q, "approved-next")
	if err != nil {
		t.Fatal(err)
	}
	next := q
	next.Proof = "approved-next"
	next.Change = &FollowupChange{Prior: before.Followup, Edition: before.Edition, Version: before.Version, Key: "correction", Difference: "diff-ref"}
	// 仅已有核准差异才调用真实更正，未获回执前两版均不放行。
	id := mustFollowup(t, c, next)
	if id.Edition != 2 || followupID(id.PriorID) != lease.Followup {
		t.Fatal("更正未保留前件")
	}
	if _, err = reviewDay65(ctx, c, q, q.Proof); err == nil {
		t.Fatal("旧件复活")
	}
	if _, err = reviewDay65(ctx, c, next, next.Proof); err == nil {
		t.Fatal("未确认更正视作采用")
	}
}

// TestPER0065DailyOwner 登记经办就是责任人时，两种请求应核到同一原件，不能借旧成员换人。
func TestPER0065DailyOwner(t *testing.T) {
	ctx, c, q := t.Context(), followupDatabase(t), dailyRequest()
	lease := mustClaim(t, c, deliveryClaim(t, c), "SEND")
	answerDelivery(t, c, lease, deliveryAnswer(lease, "ACCEPTED"))
	explicit := q
	explicit.OwnerBinding, explicit.OwnerKey = q.Actor.Binding, q.Actor.Key
	want, err := reviewDay65(ctx, c, explicit, q.Proof)
	if err != nil || want.Followup != lease.Followup {
		t.Fatal("原责任人未核对", err)
	}
	rejectWrongOwner65(t, c, q, explicit)
	if got, err := reviewDay65(ctx, c, q, q.Proof); err != nil || got != want {
		t.Fatal("同一责任人原件不一致", err)
	}
}

// rejectWrongOwner65 不得将换绑后的经办或错误明示身份替换为登记时的责任人。
func rejectWrongOwner65(t *testing.T, c *ent.Client, q, explicit FollowupRequest) {
	t.Helper()
	wrong := []FollowupRequest{q, explicit}
	wrong[0].Actor.Binding++
	wrong[1].OwnerKey = "another"
	for _, bad := range wrong {
		if _, err := reviewDay65(t.Context(), c, bad, q.Proof); err == nil {
			t.Fatal("错绑沿用回执")
		}
	}
}
