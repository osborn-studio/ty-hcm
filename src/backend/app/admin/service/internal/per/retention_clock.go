// 每份申请和工作分别计算证卡用途期限。到期仅表示需要复查，不直接判定可清除。
package per

import (
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// RetentionClock 只使用该份用途所属公司核准的时区。
type RetentionClock struct {
	Zone string // 明确的 IANA 时区
}

// RetentionDeadline 零值表示本份尚未起算或本工作的计时已撤销。
type RetentionDeadline struct {
	At time.Time // 到期日首个有效当地时刻
}

// Due 迟办按正式日期补算，不从实际确认时刻重新起算。
func (d RetentionDeadline) Due(now time.Time) bool {
	return !d.At.IsZero() && !now.IsZero() && !now.Before(d.At)
}

// ApplicationEnd 只传本份申请的事实。新单不得继承原件的截止日。
type ApplicationEnd struct {
	FirstEnd string // 本份原件之前的正式结束日，未结束为空
	Day      string // 本次操作业务日
	Final    bool   // 仅取消、终止、确认未入职或删除含资料的未提交修订
}

// Application 退回、暂未办成不启动计时，重新填写不能延长这份原件的期限。
func (c RetentionClock) Application(a ApplicationEnd) (RetentionDeadline, error) {
	if !a.Final && a.FirstEnd == "" {
		return RetentionDeadline{}, nil
	}
	day, err := a.first()
	if err != nil {
		return RetentionDeadline{}, err
	}
	// 单据结束次日为第一天，第三十一天开始时到期。
	start := day.AddDate(0, 0, 1)
	return c.deadline(start.AddDate(0, 0, 30))
}

// first 对同份原件取最早的正式结束日，拒绝用新日掩盖不明旧日。
func (a ApplicationEnd) first() (time.Time, error) {
	if !a.Final {
		return parseDay(a.FirstEnd)
	}
	day, err := parseDay(a.Day)
	if err != nil || a.FirstEnd == "" {
		return day, err
	}
	first, err := parseDay(a.FirstEnd)
	if err != nil || first.Before(day) {
		return first, err
	}
	return day, nil
}

// deadline 计期只使用到期日，不要求起算日存在有效零点。
func (c RetentionClock) deadline(due time.Time) (RetentionDeadline, error) {
	if c.Zone == "" || c.Zone == "Local" || due.Year() > 9999 {
		return RetentionDeadline{}, orgfacts.ErrInvalid
	}
	loc, err := time.LoadLocation(c.Zone)
	if err != nil {
		return RetentionDeadline{}, orgfacts.ErrInvalid
	}
	return firstRetentionInstant(due, loc)
}

// firstRetentionInstant 在目标公历日前后覆盖所有当地偏移，按时序取首个真实时刻。
func firstRetentionInstant(day time.Time, loc *time.Location) (RetentionDeadline, error) {
	for at := day.AddDate(0, 0, -1).In(loc); at.Before(day.AddDate(0, 0, 1)); {
		_, offset := at.Zone()
		_, end := at.ZoneBounds()
		// 每个恒定偏移区间取当地零点与区间首时刻中较晚者，跳过不存在的时段。
		first := day.Add(-time.Duration(offset) * time.Second).In(loc)
		if first.Before(at) {
			first = at
		}
		if (end.IsZero() || first.Before(end)) && first.Format(time.DateOnly) == day.Format(time.DateOnly) {
			return RetentionDeadline{At: first}, nil
		}
		if end.IsZero() || !end.After(at) {
			break
		}
		at = end
	}
	// 整个日期被跳过时不猜测一个其他日期。
	return RetentionDeadline{}, orgfacts.ErrInvalid
}

// ExitCorrection 仅当更正实际办成时采用，办理时刻不参与到期计算。
type ExitCorrection struct {
	Effective bool   // 更正已经生效
	Cancel    bool   // 撤销这份工作的离职
	LastDay   string // 更正后的最后工作日，与撤销互斥
}

// Work 最后工作日次日起满六个自然月。无更正时传零值。
func (c RetentionClock) Work(last string, change ExitCorrection) (RetentionDeadline, error) {
	day, err := change.day(last)
	if err != nil || change.Effective && change.Cancel {
		return RetentionDeadline{}, err
	}
	// 起算日与最后工作日必须分开计算。
	start := day.AddDate(0, 0, 1)
	return c.deadline(sixMonthsFrom(start))
}

// day 原日期须能核实，撤销不能同时延后，未生效的改期不参与计算。
func (change ExitCorrection) day(last string) (time.Time, error) {
	day, err := parseDay(last)
	if err != nil || !change.Effective {
		return day, err
	}
	if !change.Cancel {
		return parseDay(change.LastDay)
	}
	if change.LastDay != "" {
		return time.Time{}, orgfacts.ErrInvalid
	}
	return time.Time{}, nil
}

// sixMonthsFrom 从目标月一日定位对应日。无对应日时到次月一日为止。
func sixMonthsFrom(start time.Time) time.Time {
	first := time.Date(start.Year(), start.Month()+6, 1, 0, 0, 0, 0, time.UTC)
	next := first.AddDate(0, 1, 0)
	if start.Day() > next.AddDate(0, 0, -1).Day() {
		return next
	}
	return first.AddDate(0, 0, start.Day()-1)
}
