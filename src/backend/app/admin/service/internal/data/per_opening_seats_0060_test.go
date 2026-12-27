// 名单采用只用本组修订，核对实际两片转实与冒用他人主岗的回滚结果。
package data

import (
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// openingSeats60 用第 5 批的真实岗位、分段额度和合成工作，仅把结束日改为名单的开放主岗。
func openingSeats60(t *testing.T) (*ent.Client, perstore.ImportReceipt, perstore.OpeningDecision) {
	t.Helper()
	c, db := seatDatabase(t, 99998)
	seedFollowup(t, db, seatSources)
	seedFollowup(t, db, strings.ReplaceAll(followupWork, "'2028-03-01'", "NULL"))
	// 两个额度版本应在闰日切片，均指向同一实际任职段。
	q := newSeatOrder(1)
	need := q.Jobs[0].Need
	need.Job, need.FTE = "segment", "1"
	area := per.ActionArea{Company: "A", Store: "11", Book: 1}
	row := perstore.OpeningRow{Area: area, Enabled: need.Period.From, Origin: "company-original", Person: "person", Job: need}
	d := perstore.OpeningDecision{Action: "APPLY", Group: 77}
	d.Plan.Create = []perstore.OpeningRow{row}
	d.Plan.Occupy = []per.SeatPart{
		{Job: need.Job, Quota: need.Quota, Unit: 1, Period: orgfacts.Period{From: row.Enabled, Until: "2028-02-29"}},
		{Job: need.Job, Quota: need.Quota, Unit: 1, Period: orgfacts.Period{From: "2028-02-29"}},
	}
	return c, seatReceipt60(row), d
}

// seatReceipt60 同次核实的业务账套和修订取原单编号，不用批次账套代替。
func seatReceipt60(row perstore.OpeningRow) perstore.ImportReceipt {
	k := perstore.ImportRef{Tenant: 1, Book: 1, Group: 77, Batch: 1, Attempt: "same-attempt"}
	mirror := perstore.ImportMirror{RevisionBook: 1, RevisionCase: 1, Revision: 1, Use: "REVIEW", Attempt: k.Attempt, CommandBook: 1, CommandCase: 1}
	link := perstore.ImportLink{Ref: k, Route: perstore.ImportRoute{Origin: row.Origin, Book: 1, Row: 2}, Mirror: mirror}
	return perstore.ImportReceipt{Ref: k, State: "ACCEPTED", Lines: []perstore.ImportLink{link}}
}

// applySeats60 正式资料和席位在调用方事务内，席位拒绝时整组不提交。
func applySeats60(t *testing.T, c *ent.Client, r perstore.ImportReceipt, d perstore.OpeningDecision) error {
	t.Helper()
	return staffTransaction(t.Context(), c, func(tx *ent.Tx) error {
		return BindOpeningSeats(t.Context(), tx, r, d)
	})
}

// TestPER0060OpeningSeats 只新增实占，不发新号或保留已转实的预留。
func TestPER0060OpeningSeats(t *testing.T) {
	c, r, d := openingSeats60(t)
	if err := applySeats60(t, c, r, d); err != nil {
		t.Fatal(err)
	}
	checkUsedSeats(t, c, newSeatOrder(1))
	if c.HcmPerNumberHold.Query().CountX(t.Context()) != 0 {
		t.Fatal("启用误争号")
	}
}

// TestPER0060OpeningRollback 串人、漏片、跨尝试或同组后续公司失败都不能残留部分实占。
func TestPER0060OpeningRollback(t *testing.T) {
	c, r, d := openingSeats60(t)
	for name, change := range seatFaults60() {
		t.Run(name, func(t *testing.T) {
			a, b := r, d
			a.Lines = append([]perstore.ImportLink{}, r.Lines...)
			b.Plan.Create = append([]perstore.OpeningRow{}, d.Plan.Create...)
			change(&a, &b)
			if err := applySeats60(t, c, a, b); err == nil || c.HcmPerSeat.Query().CountX(t.Context()) != 0 {
				t.Fatal("错误批准或残留席位", err)
			}
		})
	}
}

// seatFaults60 一次只变更一项批准依据。
func seatFaults60() map[string]func(*perstore.ImportReceipt, *perstore.OpeningDecision) {
	return map[string]func(*perstore.ImportReceipt, *perstore.OpeningDecision){
		"漏额度": func(_ *perstore.ImportReceipt, d *perstore.OpeningDecision) { d.Plan.Occupy = d.Plan.Occupy[:1] },
		"冒用":  func(_ *perstore.ImportReceipt, d *perstore.OpeningDecision) { d.Plan.Create[0].Person = "other" },
		"借用":  func(r *perstore.ImportReceipt, _ *perstore.OpeningDecision) { r.Lines[0].Mirror.Attempt = "other" },
		"改店":  func(_ *perstore.ImportReceipt, d *perstore.OpeningDecision) { d.Plan.Create[0].Area.Store = "12" },
		"查原单": func(_ *perstore.ImportReceipt, d *perstore.OpeningDecision) { d.Action = "QUERY" },
		"新公司缺段": func(_ *perstore.ImportReceipt, d *perstore.OpeningDecision) {
			next := d.Plan.Create[0]
			next.Area.Company, next.Origin = "B", "company2"
			d.Plan.Create = append(d.Plan.Create, next)
		},
	}
}
