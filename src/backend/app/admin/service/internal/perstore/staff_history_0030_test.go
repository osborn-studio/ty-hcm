// 原号按企业、目标公司和已核自然人根回查，别号不改挂。
package perstore

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// previousStaff 是旧号归属与原离职已核清的返聘样本。
func previousStaff() StaffLookup {
	return StaffLookup{TenantID: 1, Company: "J", Root: "a", Start: "2026-02-01", Complete: true, CanRead: true,
		Rehire: true, History: []StaffWork{
			{TenantID: 1, Company: "J", Root: "a", Number: "0007", Period: orgfacts.Period{From: "2020-01-01", Until: "2021-01-01"}, Confirmed: true},
			{TenantID: 1, Company: "Y", Root: "b", Number: "0007", Period: orgfacts.Period{From: "2020-01-01"}},
			{TenantID: 1, Company: "J", Root: "a", Number: "X003", Period: orgfacts.Period{From: "2019-01-01", Until: "2020-01-01"}, Confirmed: true},
		}}
}

// TestPER0030Rehire 核实跨店、调回、改名和旧号前零不变，首次跨公司不配号。
func TestPER0030Rehire(t *testing.T) {
	q := previousStaff()
	q.Renamed, q.NameEvidence = true, "proof"
	got, err := q.Resolve()
	if err != nil || got != "0007" {
		t.Fatalf("未沿原号 %s %v", got, err)
	}
	// 更换目标公司，另一人的同号不代表本人曾任职。
	q.Company, q.Rehire = "Y", false
	got, err = q.Resolve()
	if err != nil || got != "" {
		t.Fatalf("首次到该公司不应提前发号 %s %v", got, err)
	}
}

// TestPER0030Uncertain 疑点、越权、并列及未确认离职均不能视作新人。
func TestPER0030Uncertain(t *testing.T) {
	for _, change := range []func(*StaffLookup){
		func(q *StaffLookup) { q.History = nil }, func(q *StaffLookup) { q.CanRead = false },
		func(q *StaffLookup) { q.History[0].Confirmed = false }, func(q *StaffLookup) { q.Renamed = true },
		func(q *StaffLookup) { q.Start = "2020-12-31" }, func(q *StaffLookup) { q.Complete = false },
		func(q *StaffLookup) { q.History[1].Company = "J" }, func(q *StaffLookup) { q.History[2].Period = q.History[0].Period },
		func(q *StaffLookup) { q.History[0].Period.Until = "" }, func(q *StaffLookup) { q.History[0].Period.From = "bad" },
	} {
		// 逐个还原独立历史，不让上个失败影响本次判断。
		q := previousStaff()
		change(&q)
		if got, err := q.Resolve(); err == nil || got != "" {
			t.Fatal("疑点未核实仍返回号或允许新号")
		}
	}
}

// TestPER0030Trace 按公司、当前根及当地日回查历史别号，不能跨企业或越权。
func TestPER0030Trace(t *testing.T) {
	q := previousStaff()
	q.Start = "2019-12-31"
	if no, err := q.NumberOnDay(); err != nil || no != "X003" {
		t.Fatal("未查到旧别号", no, err)
	}
	// 交接当天仅返回新段，末日之后及越权不返回任何号。
	q.Start = "2020-01-01"
	if no, err := q.NumberOnDay(); err != nil || no != "0007" {
		t.Fatal("未查到当日号", no, err)
	}
	checkInvalidTrace(t, q.Start)
}

// checkInvalidTrace 越权、跨企业、日期空缺或映射重叠不得回显。
func checkInvalidTrace(t *testing.T, day string) {
	t.Helper()
	for _, change := range []func(*StaffLookup){
		func(s *StaffLookup) { s.CanRead = false }, func(s *StaffLookup) { s.TenantID = 2 },
		func(s *StaffLookup) { s.Start = "2021-01-01" }, func(s *StaffLookup) { s.History[2].Period = s.History[0].Period },
	} {
		before := previousStaff()
		before.Start = day
		change(&before)
		if no, err := before.NumberOnDay(); no != "" || err == nil {
			t.Fatal("错误回显历史号")
		}
	}
}
