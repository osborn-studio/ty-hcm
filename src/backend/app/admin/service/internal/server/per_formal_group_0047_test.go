// 0047 切换后按两个正式组合办理换组。此文件不造工资、工作、期间轴或目标批准来源。
package server_test

import (
	"errors"
	"testing"
	"time"

	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// nextGroup47 第二套责任与工资组合单独核准，不覆盖入职工资组。
func (x *formal0037) nextGroup47(t *testing.T, day time.Time) int64 {
	t.Helper()
	duty := dutyBody44("co1")
	duty["group"] = "pay3"
	d := x.publication11(t, "APPROVAL", "DUTY", duty)
	d.Draft.Key, d.Draft.From = "duty-next", day.Format(time.DateOnly)
	x.confirmDraft11(t, x.maker, x.checkerHR, d)
	// 原单位、币种不变。仅换组时沿用原金额。
	pay := object{"group": "pay3", "payor": "co1", "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1}
	r := x.publication11(t, "APPROVAL", "PAYROLL", pay)
	r.Draft.Key, r.Draft.From = "next-payroll", d.Draft.From
	return x.confirmDraft11(t, x.maker, x.checkerHR, r)
}

// formalOnly47 不能以切换期批准件或合成的旧目标、锁期补全新办。
func (x *formal0037) formalOnly47(t *testing.T) {
	t.Helper()
	q := x.db.Client.HcmPerPolicy.Query().Where(p.Or(p.State("LEGACY"), p.PolicyKeyHasPrefix("transfer-"), p.PolicyKeyHasPrefix("term-period-")))
	if q.ExistX(x.ctx) {
		t.Fatal("存在旧政策、旧调动目标或外部期间证明")
	}
}

// TestPER0047FormalGroupPolicies 先验证空库可独立准备两套正式组合，生效日前后各按原日取证。
func TestPER0047FormalGroupPolicies(t *testing.T) {
	x := startFormal0037(t)
	from, err := time.Parse(time.DateOnly, x.day)
	ensure(t, err)
	day := from.AddDate(0, 0, 1)
	id := x.nextGroup47(t, day)
	q := perstore.Lookup{Tenant: 1, Book: x.book.ID, Store: "4001", Day: from}
	request := perstore.DutyRequest{Company: "co1", Group: "pay3"}
	if _, err = q.Duty(x.ctx, x.db.Client, request); !errors.Is(err, perstore.ErrDutyMissing) {
		t.Fatal("提前取到未生效的接收工资组合", err)
	}
	// 到日后两个组同时存在，选组不依赖旧目标号或政策键。
	q.Day = day
	next, err := q.Duty(x.ctx, x.db.Client, request)
	ensure(t, err)
	old, err := q.Duty(x.ctx, x.db.Client, perstore.DutyRequest{Company: "co1", Group: "pay2"})
	ensure(t, err)
	if old.Payroll.ID == id || next.Payroll.ID != id || old.Duty.ID == next.Duty.ID || next.PayGroup != "pay3" || old.PayGroup != "pay2" {
		t.Fatal("切换后的两套工资组或责任版本串用")
	}
	x.formalOnly47(t)
}
