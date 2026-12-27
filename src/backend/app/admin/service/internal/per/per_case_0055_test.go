// 逐用途期限只计算所属公司零点，不连接仓储，不触发清除。
package per_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// checkRetention 校验约定的当地零点和紧邻的两个时刻。
func checkRetention(t *testing.T, got per.RetentionDeadline, err error, want string) {
	t.Helper()
	if err != nil || got.At.Format(time.RFC3339) != want {
		t.Fatalf("期望 %s，实际 %v，错误 %v", want, got.At, err)
	}
	if got.Due(got.At.Add(-time.Nanosecond)) || !got.Due(got.At.UTC()) || !got.Due(got.At.AddDate(0, 0, 1)) {
		t.Fatal("期限边界应当在到期日首个当地时刻切换")
	}
}

// TestPER0055Application 原单正式结束次日开始，满三十个自然日才到期。
func TestPER0055Application(t *testing.T) {
	for zone, want := range map[string]string{"UTC": "2027-01-01T00:00:00Z", "Asia/Shanghai": "2027-01-01T00:00:00+08:00", "America/New_York": "2027-01-01T00:00:00-05:00"} {
		clock := per.RetentionClock{Zone: zone}
		d, err := clock.Application(per.ApplicationEnd{Day: "2026-12-01", Final: true})
		checkRetention(t, d, err, want)
	}
}

// TestPER0055Reopen 退回与暂未办成无期限，重开或再次终结不能延长原件的期限。
func TestPER0055Reopen(t *testing.T) {
	c := per.RetentionClock{Zone: "Asia/Shanghai"}
	input := per.ApplicationEnd{Day: "2026-12-20"}
	got, err := c.Application(input)
	if err != nil || !got.At.IsZero() || got.Due(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("退回不计期", err)
	}
	input.FirstEnd = "2026-12-01"
	for _, final := range []bool{false, true} {
		input.Final = final
		got, err = c.Application(input)
		checkRetention(t, got, err, "2027-01-01T00:00:00+08:00")
	}
	// 另起新单独立计期。
	input.FirstEnd = ""
	got, err = c.Application(input)
	checkRetention(t, got, err, "2027-01-20T00:00:00+08:00")
}

// TestPER0055Daylight 跨夏令时也应保留全部当地自然日。
func TestPER0055Daylight(t *testing.T) {
	c := per.RetentionClock{Zone: "America/New_York"}
	for end, want := range map[string]string{"2026-03-01": "2026-04-01T00:00:00-04:00", "2026-10-10": "2026-11-10T00:00:00-05:00"} {
		got, err := c.Application(per.ApplicationEnd{Day: end, Final: true})
		checkRetention(t, got, err, want)
	}
}

// TestPER0055Invalid 拒绝整日不存在及无法表示的业务日期。
func TestPER0055Invalid(t *testing.T) {
	for zone, day := range map[string]string{"": "2026-12-01", "Local": "2026-12-01", "Bad/Zone": "2026-12-01", "UTC": "9999-12-01", "Pacific/Apia": "2011-11-29"} {
		c := per.RetentionClock{Zone: zone}
		got, err := c.Application(per.ApplicationEnd{Day: day, Final: true})
		if err != orgfacts.ErrInvalid || !got.At.IsZero() {
			t.Errorf("异常零点 %s %s 被采用", zone, day)
		}
	}
	// 单独验证原件正式结束日。
	c := per.RetentionClock{Zone: "UTC"}
	for _, day := range []string{"", "2026-02-29", "0000-01-01", "2026-1-01", "9999-12-31"} {
		got, err := c.Application(per.ApplicationEnd{Day: day, Final: true})
		if err != orgfacts.ErrInvalid || !got.At.IsZero() {
			t.Errorf("非法结束日 %s 被采用", day)
		}
	}
}

// TestPER0055SixMonths 最后工作日次日同号加六个月，无对应日时只跨至次月一日。
func TestPER0055SixMonths(t *testing.T) {
	c := per.RetentionClock{Zone: "Asia/Shanghai"}
	for last, want := range map[string]string{
		"2026-12-23": "2027-06-24", "2026-08-31": "2027-03-01", "2026-08-30": "2027-03-01",
		"2026-08-28": "2027-03-01", "2027-08-28": "2028-02-29", "2027-08-29": "2028-03-01",
		"2027-03-30": "2027-10-01", "2028-02-29": "2028-09-01", "2026-11-29": "2027-05-30",
	} {
		got, err := c.Work(last, per.ExitCorrection{})
		checkRetention(t, got, err, want+"T00:00:00+08:00")
	}
}

// TestPER0055Correct 追溯确认立即补算，改期实际生效前不改变期限。
func TestPER0055Correct(t *testing.T) {
	c := per.RetentionClock{Zone: "UTC"}
	now := time.Date(2027, 7, 1, 1, 2, 3, 0, time.UTC)
	change := per.ExitCorrection{LastDay: "2027-02-05"}
	d, e := c.Work("2026-12-23", change)
	checkRetention(t, d, e, "2027-06-24T00:00:00Z")
	if !d.Due(now) {
		t.Fatal("迟办被延长")
	}
	// 延后已生效，用新最后工作日重新计期。
	change.Effective = true
	revised, e := c.Work("2026-12-23", change)
	checkRetention(t, revised, e, "2027-08-06T00:00:00Z")
	if revised.Due(now) {
		t.Fatal("仍按旧日期到期")
	}
}

// TestPER0055Cancel 撤销生效才停止本次工作，不影响另一份工作。
func TestPER0055Cancel(t *testing.T) {
	c := per.RetentionClock{Zone: "Asia/Shanghai"}
	change := per.ExitCorrection{Cancel: true}
	old, e := c.Work("2026-12-23", change)
	checkRetention(t, old, e, "2027-06-24T00:00:00+08:00")
	change.Effective = true
	stopped, e := c.Work("2026-12-23", change)
	if e != nil || !stopped.At.IsZero() || stopped.Due(old.At) {
		t.Fatal("撤销后仍计时")
	}
	other, e := c.Work("2026-12-23", per.ExitCorrection{})
	checkRetention(t, other, e, "2027-06-24T00:00:00+08:00")
}

// TestPER0055CorrectionGuard 日期异常或更正语义冲突不生成到期时间。
func TestPER0055CorrectionGuard(t *testing.T) {
	c := per.RetentionClock{Zone: "UTC"}
	for _, change := range []per.ExitCorrection{
		{Effective: true}, {Effective: true, LastDay: "2027-02-29"}, {Effective: true, Cancel: true, LastDay: "2027-01-01"},
	} {
		if d, e := c.Work("2026-12-23", change); e != orgfacts.ErrInvalid || !d.At.IsZero() {
			t.Fatal("异常更正被采用")
		}
	}
	// 缺少日期、非法月末和次年溢出同样拒绝。
	for _, last := range []string{"", "9999-12-31", "9999-07-01", "2026-11-31"} {
		if d, e := c.Work(last, per.ExitCorrection{}); e != orgfacts.ErrInvalid || !d.At.IsZero() {
			t.Fatal("异常最后工作日被采用")
		}
	}
	if d, e := c.Application(per.ApplicationEnd{FirstEnd: "不明", Day: "2026-11-30", Final: true}); e != orgfacts.ErrInvalid || !d.At.IsZero() {
		t.Fatal("原结束日未核清")
	}
}

// TestPER0055MidnightGap 南美两个时区在进入夏令时的日期从当地一点开始。
func TestPER0055MidnightGap(t *testing.T) {
	for _, v := range []struct{ zone, day, want string }{
		{"America/Sao_Paulo", "2018-10-04", "2018-11-04T01:00:00-02:00"},
		{"America/Santiago", "2019-08-08", "2019-09-08T01:00:00-03:00"},
		// 只有起算日缺少零点，不影响正常到期日。
		{"America/Sao_Paulo", "2018-11-03", "2018-12-04T00:00:00-02:00"},
		{"America/Santiago", "2019-09-07", "2019-10-08T00:00:00-03:00"},
	} {
		c := per.RetentionClock{Zone: v.zone}
		got, e := c.Application(per.ApplicationEnd{Day: v.day, Final: true})
		checkRetention(t, got, e, v.want)
	}
}

// TestPER0055WorkGap 六个自然月也只看实际到期日，不能从起算时分平移。
func TestPER0055WorkGap(t *testing.T) {
	c := per.RetentionClock{Zone: "America/Sao_Paulo"}
	due, e := c.Work("2018-05-03", per.ExitCorrection{})
	checkRetention(t, due, e, "2018-11-04T01:00:00-02:00")
	due, e = c.Work("2018-11-03", per.ExitCorrection{})
	checkRetention(t, due, e, "2019-05-04T00:00:00-03:00")
}
