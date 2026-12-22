// 业务日、工作地日历和核算账套的时区是独立依据。
package per

import (
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// CalendarBasis 由已批准的工作地日历、企业和账套配置共同还原。
type CalendarBasis struct {
	BusinessZone string          // 企业业务时区
	WorkZone     string          // 任职地时区
	BookZone     string          // 工资账套时区
	Worksite     string          // 适用工作地
	Calendar     string          // 属地日历编号
	Period       orgfacts.Period // 适用期间
	Revision     int64           // 来源版本
	Proof        string          // 核准凭据
}

// DayDecision 同一个实际切换时刻只能采用核准的起算日。
type DayDecision struct {
	At    time.Time // 实际变更时刻
	From  string    // 新责任首个业务日
	Proof string    // 切换日归属的批准件
}

// CheckCalendar 按所有版本边界分别核唯一适用日历。
func CheckCalendar(a orgfacts.Assignment, rows []CalendarBasis) error {
	var bounds []orgfacts.Period
	for _, r := range rows {
		bounds = append(bounds, r.Period)
	}
	parts, err := timelineParts(a.Period, bounds)
	if err != nil {
		return err
	}
	// 未来版本和开放尾段都不能省略。
	for _, p := range parts {
		if err = calendarPart(a.Worksite, rows, p); err != nil {
			return err
		}
	}
	return nil
}

// calendarPart 同一工作地不能有两套并行有效的日历依据。
func calendarPart(worksite string, rows []CalendarBasis, part orgfacts.Period) error {
	found := false
	for _, r := range rows {
		if !intersectsWindow(part, r.Period) {
			continue
		}
		if found || worksite == "" || r.Worksite != worksite {
			return orgfacts.ErrConflict
		}
		if err := r.valid(part); err != nil {
			return err
		}
		// 同一切片不能再采用第二个版本。
		found = true
	}
	if !found {
		return orgfacts.ErrMissing
	}
	return nil
}

// valid 核对当地零点，不能以运行机器的默认时区替代。
func (c CalendarBasis) valid(p orgfacts.Period) error {
	if c.Revision <= 0 || strings.TrimSpace(c.Proof) == "" || strings.TrimSpace(c.Calendar) == "" {
		return orgfacts.ErrMissing
	}
	probe, err := finiteProbe(p)
	if err != nil {
		return err
	}
	// 三种依据分别验证，不允许回退到本地默认时区。
	for _, zone := range []string{c.BusinessZone, c.WorkZone, c.BookZone} {
		if _, _, err = PeriodBounds(probe, zone); err != nil {
			return err
		}
	}
	return nil
}

// BookDay 只处理已在授权上下文核准的账套责任边界。
func (c CalendarBasis) BookDay(at time.Time, d DayDecision) (string, error) {
	loc, err := time.LoadLocation(c.BookZone)
	if err != nil || at.IsZero() || c.BookZone == "" || c.BookZone == "Local" {
		return "", orgfacts.ErrInvalid
	}
	local := at.In(loc)
	day := local.Format(time.DateOnly)
	if _, err = parseDay(day); err != nil {
		return "", err
	}
	// 正好位于零点的切换归当日，其他时刻必须有同一切换的核准决定。
	if isMidnight(local, day) && local.Nanosecond() == 0 {
		return day, nil
	}
	return d.approved(at, local, day)
}

// approved 签批日必须是变更当日或紧邻的下一自然日。
func (d DayDecision) approved(at, local time.Time, day string) (string, error) {
	if !d.At.Equal(at) || strings.TrimSpace(d.Proof) == "" {
		return "", orgfacts.ErrMissing
	}
	next, err := nextDay(local)
	if err != nil || d.From != day && d.From != next {
		return "", orgfacts.ErrConflict
	}
	return d.From, nil
}
