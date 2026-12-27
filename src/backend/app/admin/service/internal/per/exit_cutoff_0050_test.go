// 离职按生效变动和批准的锁期核准日期，实际截止以工作地日历为准。
package per

import (
	"slices"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// TestPER0050LastDay 先核最近生效变动，再找不在已核准锁期内的最早工作日。
func TestPER0050LastDay(t *testing.T) {
	facts := ExitDateBasis{First: "2026-12-01", Effective: []ExitMovement{
		{Kind: "SECONDMENT", Day: "2026-12-20"}, {Kind: "TRANSFER", Day: "2026-12-14"},
		{Kind: "SECONDMENT_END", Day: "2026-12-25"}, {Kind: "RETURN", Day: "2026-12-26"},
		{Kind: "PART_TIME_END", Day: "2026-12-27"},
	}}
	// 补办时支援已结束并回原店，仍按支援开始日判最早日期。
	checkLastDay0050(t, facts, "2026-12-19", exitWant0050{"2026-12-20", orgfacts.ErrConflict})
	checkLastDay0050(t, facts, "2026-12-20", exitWant0050{"2026-12-20", nil})
	checkLastDay0050(t, facts, "2026-12-24", exitWant0050{"2026-12-20", nil})
	// 乱序相接的锁期不能留出不存在的可选日。
	facts.Locked = []orgfacts.Period{{From: "2026-12-22", Until: "2026-12-25"}, {From: "2026-12-20", Until: "2026-12-22"}}
	checkLastDay0050(t, facts, "2026-12-24", exitWant0050{"2026-12-25", orgfacts.ErrConflict})
	checkLastDay0050(t, facts, "2026-12-25", exitWant0050{"2026-12-25", nil})
}

// exitWant0050 同时给出可选日期和冲突分类。
type exitWant0050 struct {
	earliest string // 最早可选日期。
	err      error  // 拒绝原因。
}

// checkLastDay0050 同时断言最早允许日和原输入顺序，避免覆盖历史事实。
func checkLastDay0050(t *testing.T, f ExitDateBasis, day string, want exitWant0050) {
	t.Helper()
	before, changes := slices.Clone(f.Locked), slices.Clone(f.Effective)
	got, err := f.Check(day)
	// 非法或被锁的日期不能被静默替换成首个可选日。
	if got != want.earliest || err != want.err || !slices.Equal(before, f.Locked) || !slices.Equal(changes, f.Effective) {
		t.Fatalf("最后工作日 %s，最早 %s，错误 %v", day, got, err)
	}
}

// TestPER0050LateLock 较晚独立锁段拦截整段补办，只有首个失效日以后才可填写。
func TestPER0050LateLock(t *testing.T) {
	f := ExitDateBasis{First: "2026-02-01", Locked: []orgfacts.Period{{From: "2026-02-10", Until: "2026-02-12"}}}
	checkLastDay0050(t, f, "2026-02-09", exitWant0050{"2026-02-12", orgfacts.ErrConflict})
	checkLastDay0050(t, f, "2026-02-10", exitWant0050{"2026-02-12", orgfacts.ErrConflict})
	checkLastDay0050(t, f, "2026-02-11", exitWant0050{"2026-02-12", orgfacts.ErrConflict})
	checkLastDay0050(t, f, "2026-02-12", exitWant0050{"2026-02-12", nil})
	// 长期锁定从雇佣开始覆盖时没有可推荐日期。
	f.Locked = []orgfacts.Period{{From: "2026-01-01"}}
	checkLastDay0050(t, f, "2026-02-10", exitWant0050{"", orgfacts.ErrConflict})
}

// TestPER0050WholePeriod 补办须查最后日之后的全部雇佣期间，止日为首个失效日。
func TestPER0050WholePeriod(t *testing.T) {
	f := ExitDateBasis{First: "2026-02-01", Until: "2026-03-01"}
	f.Locked = []orgfacts.Period{{From: "2026-02-10", Until: "2026-02-11"}}
	checkLastDay0050(t, f, "2026-02-09", exitWant0050{"2026-02-11", orgfacts.ErrConflict})
	checkLastDay0050(t, f, "2026-02-11", exitWant0050{"2026-02-11", nil})
	// 中间有可选空档，也不能在更晚的锁期开始前截断工作。
	f.Locked = append(f.Locked, orgfacts.Period{From: "2026-02-25", Until: "2026-02-27"})
	checkLastDay0050(t, f, "2026-02-15", exitWant0050{"2026-02-27", orgfacts.ErrConflict})
	checkLastDay0050(t, f, "2026-02-28", exitWant0050{"2026-02-27", nil})
	f.Locked = []orgfacts.Period{{From: f.Until}, {From: "2026-03-02", Until: "2026-03-04"}}
	checkLastDay0050(t, f, "2026-02-09", exitWant0050{f.First, nil})
	checkLastDay0050(t, f, f.Until, exitWant0050{f.First, orgfacts.ErrConflict})
}

// TestPER0050NoDate 末段直到雇佣原止日都受锁时，没有合法推荐日期。
func TestPER0050NoDate(t *testing.T) {
	f := ExitDateBasis{First: "2026-02-01", Until: "2026-03-01"}
	for _, end := range []string{"", "2026-03-01", "2026-03-07"} {
		f.Locked = []orgfacts.Period{{From: "2026-02-28", Until: end}}
		checkLastDay0050(t, f, "2026-02-04", exitWant0050{"", orgfacts.ErrConflict})
	}
	// 雇佣未定止日时，未来锁期仍可能影响补办。
	f.Until = ""
	f.Locked = []orgfacts.Period{{From: "2026-04-01", Until: "2026-04-05"}}
	checkLastDay0050(t, f, "2026-02-04", exitWant0050{"2026-04-05", orgfacts.ErrConflict})
	f.Locked[0].Until = ""
	checkLastDay0050(t, f, "2026-02-04", exitWant0050{"", orgfacts.ErrConflict})
	f.Until = f.First
	checkLastDay0050(t, f, "2026-02-04", exitWant0050{"", orgfacts.ErrInvalid})
}

// TestPER0050InvalidFacts 畸形输入或未知变动不能推定允许补办。
func TestPER0050InvalidFacts(t *testing.T) {
	f := ExitDateBasis{First: "2026-02-01"}
	for _, day := range []string{"", "2026-02-29", "2026-2-01", "9999-12-31"} {
		checkLastDay0050(t, f, day, exitWant0050{"", orgfacts.ErrInvalid})
	}
	// 已生效变动不可早于对应雇佣，未知分类不能默认为自然结束。
	for _, m := range []ExitMovement{{Kind: "GRADE", Day: "2026-01-31"}, {Kind: "UNKNOWN", Day: "2026-02-20"}, {Kind: "RETURN", Day: "bad"}} {
		checkLastDay0050(t, ExitDateBasis{First: f.First, Effective: []ExitMovement{m}}, "2026-02-28", exitWant0050{"", orgfacts.ErrInvalid})
	}
	f.Locked = []orgfacts.Period{{From: "2026-02-12", Until: "2026-02-11"}}
	checkLastDay0050(t, f, "2026-02-28", exitWant0050{"", orgfacts.ErrInvalid})
}

// TestPER0050Movement 各类已生效的业务变动都限制补办日期，不能只看支援。
func TestPER0050Movement(t *testing.T) {
	for _, kind := range []string{"PRIMARY", "STATUS", "GRADE", "PAY_BASIS", "RELATION", "TRANSFER", "SECONDMENT", "PART_TIME"} {
		t.Run(kind, func(t *testing.T) {
			b := ExitDateBasis{First: "2026-01-01", Effective: []ExitMovement{{Kind: kind, Day: "2026-02-01"}}}
			checkLastDay0050(t, b, "2026-01-31", exitWant0050{"2026-02-01", orgfacts.ErrConflict})
			checkLastDay0050(t, b, "2026-02-01", exitWant0050{"2026-02-01", nil})
		})
	}
}

// schedule0050 构造一份已获批、尚未确认的具体工作安排。
func schedule0050() ExitSchedule {
	return ExitSchedule{Tenant: 1, Employment: "job-A", State: "PENDING", Zone: "Asia/Shanghai", LastDay: "2026-12-24"}
}

// TestPER0050Midnight 最后一天仍在册，过点待确认仍保留编制，不依赖撤权作业是否已跑。
func TestPER0050Midnight(t *testing.T) {
	s := schedule0050()
	cut := time.Date(2026, 12, 24, 16, 0, 0, 0, time.UTC)
	for _, at := range []time.Time{cut.Add(-time.Nanosecond), cut, cut.AddDate(0, 0, 3)} {
		status, err := s.At(at)
		// 补办批准即使已经过期，仍按原本的属地界线判定。
		if err != nil || !status.Cutoff.Equal(cut) || status.Until != "2026-12-25" || status.OffRoster == at.Before(cut) || !status.HoldCapacity {
			t.Fatalf("工作截止 %v，状态 %+v，错误 %v", at, status, err)
		}
	}
	// 确认只结束待确认保留，不推迟在册截止。
	s.State = "CONFIRMED"
	status, err := s.At(cut.AddDate(0, 0, 3))
	if err != nil || !status.OffRoster || status.HoldCapacity || !status.Cutoff.Equal(cut) {
		t.Fatal("迟办确认挪动了截止")
	}
}

// TestPER0050Calendar 用当地自然日而非固定二十四小时推算次日。
func TestPER0050Calendar(t *testing.T) {
	s := schedule0050()
	s.LastDay, s.Zone = "2026-03-08", "America/Los_Angeles"
	cut := time.Date(2026, 3, 9, 7, 0, 0, 0, time.UTC)
	status, err := s.At(cut)
	if err != nil || !status.OffRoster || !status.Cutoff.Equal(cut) {
		t.Fatal("夏令时切换当日未按当地零点截止")
	}
	// 无时间、工作或时区依据不能沿用本机时间。
	for _, zone := range []string{"Local", "", "bad/zone"} {
		s.Zone = zone
		if _, err = s.At(cut); err == nil {
			t.Fatalf("非法时区 %q 被采用", zone)
		}
	}
}

// TestPER0050Inactive 未批准、已取消、被替代和无效依据都不能再驱动截止。
func TestPER0050Inactive(t *testing.T) {
	s := schedule0050()
	at := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	if _, err := s.At(time.Time{}); err == nil {
		t.Fatal("没有观察时刻却生成截止")
	}
	// 分别破坏当前状态、工作归属或最后业务日。
	for _, alter := range []func(*ExitSchedule){
		func(v *ExitSchedule) { v.State = "DRAFT" }, func(v *ExitSchedule) { v.State = "SUPERSEDED" },
		func(v *ExitSchedule) { v.State = "CANCELLED" }, func(v *ExitSchedule) { v.Tenant = 0 },
		func(v *ExitSchedule) { v.Employment = "" }, func(v *ExitSchedule) { v.LastDay = "2026-02-30" },
	} {
		bad := s
		alter(&bad)
		if got, err := bad.At(at); err == nil || got != (ExitStatus{}) {
			t.Fatal("失效安排仍能触发截止")
		}
	}
}

// TestPER0050Segments 兼岗、支援和主职只裁当前工作，补办须覆盖已经自然结束的段。
func TestPER0050Segments(t *testing.T) {
	for _, kind := range []string{"PRIMARY", "PART_TIME", "SECONDMENT"} {
		t.Run(kind, func(t *testing.T) {
			a := orgfacts.Assignment{TenantID: 1, Employment: "job-A", Kind: kind, Period: orgfacts.Period{From: "2026-12-01", Until: "2026-12-26"}}
			checkPeriod0050(t, a, "2026-12-25")
			// 先结束或同日结束不延长，开放主职和兼岗按截止收口。
			a.Period.Until = "2026-12-23"
			checkPeriod0050(t, a, "2026-12-23")
			if kind != "SECONDMENT" {
				a.Period.Until = ""
				checkPeriod0050(t, a, "2026-12-25")
			}
			a.Employment = "job-B"
			checkPeriod0050(t, a, a.Period.Until)
		})
	}
}

// checkPeriod0050 实际编制仍使用原期间，调用方只能取得展示用副本。
func checkPeriod0050(t *testing.T, a orgfacts.Assignment, until string) {
	t.Helper()
	p, err := schedule0050().EffectivePeriod(a)
	if err != nil || p.From != a.Period.From || p.Until != until {
		t.Fatalf("期间 %+v，期望截止 %s，错误 %v", p, until, err)
	}
}

// TestPER0050InvalidSegment 开放支援、非法期间和晚于截止才开始的段不能产生空任职。
func TestPER0050InvalidSegment(t *testing.T) {
	a := orgfacts.Assignment{TenantID: 1, Employment: "job-A", Kind: "SECONDMENT", Period: orgfacts.Period{From: "2026-12-01"}}
	for _, alter := range []func(*orgfacts.Assignment){
		func(*orgfacts.Assignment) {}, func(v *orgfacts.Assignment) { v.Kind = "UNKNOWN" },
		func(v *orgfacts.Assignment) { v.Kind = "PART_TIME"; v.Period.From = "2026-12-25" },
		func(v *orgfacts.Assignment) { v.Kind = "PRIMARY"; v.Period.Until = "2026-11-30" },
	} {
		bad := a
		alter(&bad)
		// 不能以损坏的输入覆盖原始任职段。
		if p, err := schedule0050().EffectivePeriod(bad); err == nil || p != (orgfacts.Period{}) {
			t.Fatal("错误段被裁剪为有效结果")
		}
	}
}
