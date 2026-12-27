// 离职日期判定只读一份工作的核准事实，不改变实际雇佣或编制期间。
package per

import (
	"slices"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// ExitMovement 是从已生效任职和待遇事实还原的变动，终止和回店单独分类。
type ExitMovement struct {
	Kind string // 任职或待遇轴，结束类事件与开始事件分开。
	Day  string // 实际生效业务日，不是受理时间。
}

// ExitDateBasis 只接受服务端按同一工作和公司、账套、离职业务筛出的当前事实。
type ExitDateBasis struct {
	First     string            // 本次雇佣的第一天。
	Until     string            // 雇佣原期间首个失效日，未定止日时为空。
	Effective []ExitMovement    // 已生效变动，含历史支援和兼岗。
	Locked    []orgfacts.Period // 已核准且已启用的适用锁期，首尾按半开区间保存。
}

// Check 返回最早可填日和本次输入的判定。补办不受今天限制，永久锁定时没有可选日。
func (b ExitDateBasis) Check(last string) (string, error) {
	// 确保末日真实存在，且能表示其下一天。
	if _, err := BusinessPeriod(last, last); err != nil {
		return "", err
	}
	first, err := b.latestChange()
	if err != nil {
		return "", err
	}
	// 先验证全部锁期，避免漏掉异常的历史依据。
	earliest, err := b.available(first)
	if err != nil {
		return "", err
	}
	if earliest == "" || last < earliest || b.Until != "" && last >= b.Until {
		return earliest, orgfacts.ErrConflict
	}
	return earliest, nil
}

// latestChange 支援开始算变动，结束、回店和兼岗结束不抬高允许补办的下界。
func (b ExitDateBasis) latestChange() (string, error) {
	if _, err := parseDay(b.First); err != nil {
		return "", err
	}
	first := b.First
	for _, change := range b.Effective {
		// 不接受早于这份雇佣的记录或无法定位的业务日。
		if _, err := parseDay(change.Day); err != nil || change.Day < b.First {
			return "", orgfacts.ErrInvalid
		}
		switch change.Kind {
		case "PRIMARY", "STATUS", "GRADE", "PAY_BASIS", "RELATION", "TRANSFER", "SECONDMENT", "PART_TIME":
			first = max(first, change.Day)
		case "SECONDMENT_END", "RETURN", "PART_TIME_END":
			continue
		default:
			return "", orgfacts.ErrInvalid
		}
	}
	return first, nil
}

// available 离职自最后工作日当天查到原雇佣首个失效日。后段任一锁期都将可填下界推到该锁期结束。
func (b ExitDateBasis) available(first string) (string, error) {
	if !validWindow(orgfacts.Period{From: b.First, Until: b.Until}) {
		return "", orgfacts.ErrInvalid
	}
	for _, p := range b.Locked {
		if !validWindow(p) {
			return "", orgfacts.ErrInvalid
		}
		// 原雇佣截止后的锁期不相交，之前的有限锁期不会抬高已有下界。
		if first == "" || b.Until != "" && p.From >= b.Until {
			continue
		}
		if p.Until == "" {
			first = ""
		} else {
			first = max(first, p.Until)
		}
	}
	// 必须存在属于原工作且能表示次日的业务日期。
	if first == "9999-12-31" || b.Until != "" && first >= b.Until {
		return "", nil
	}
	return first, nil
}

// exitDayIn 首个失效日不属于已锁期间。
func exitDayIn(p orgfacts.Period, day string) bool {
	return p.From <= day && (p.Until == "" || day < p.Until)
}

// ExitSchedule 仅由该工作的当前已批准安排还原，申请状态不能代替截止状态。
type ExitSchedule struct {
	Tenant     uint32 // 企业。
	Employment string // 雇佣号，不能以人员号代替。
	State      string // 在用的待确认或已确认安排。
	LastDay    string // 当前批准并已生效的最后工作日。
	Zone       string // 对应工作的属地时区。
}

// ExitStatus 分离展示、访问截止和确认前的编制保留。实际撤权时点另由办理方记录。
type ExitStatus struct {
	Until        string    // 首个不在册业务日。
	Cutoff       time.Time // 该日工作地零点。
	OffRoster    bool      // 已经到达在册和工作访问截止时刻。
	HoldCapacity bool      // 仍然待确认，原编制不可分给他人。
}

// bounds 校验工作和当前批准状态，按本地日历计算最后一天的半开区间。
func (s ExitSchedule) bounds() (orgfacts.Period, time.Time, error) {
	if s.Tenant == 0 || strings.TrimSpace(s.Employment) == "" || s.Employment != strings.TrimSpace(s.Employment) {
		return orgfacts.Period{}, time.Time{}, orgfacts.ErrInvalid
	}
	// 取消和被替代的安排不能再产生停权意图。
	if s.State != "PENDING" && s.State != "CONFIRMED" {
		return orgfacts.Period{}, time.Time{}, orgfacts.ErrConflict
	}
	p, err := BusinessPeriod(s.LastDay, s.LastDay)
	if err != nil {
		return orgfacts.Period{}, time.Time{}, err
	}
	// 按指定时区独立求次日零点，不能在首日零点加二十四小时。
	_, end, err := PeriodBounds(p, s.Zone)
	return p, end, err
}

// At 过期才批准也按原界线判断，晚确认不改变人员实际截止。
func (s ExitSchedule) At(at time.Time) (ExitStatus, error) {
	if at.IsZero() {
		return ExitStatus{}, orgfacts.ErrInvalid
	}
	p, end, err := s.bounds()
	if err != nil {
		return ExitStatus{}, err
	}
	// 无论撤权任务是否已经执行，截止一到即不再计入在册。
	return ExitStatus{Until: p.Until, Cutoff: end, OffRoster: !at.Before(end), HoldCapacity: s.State == "PENDING"}, nil
}

// EffectivePeriod 只裁指定雇佣的展示和在职期间，原始期间保留作编制及改期重算依据。
func (s ExitSchedule) EffectivePeriod(a orgfacts.Assignment) (orgfacts.Period, error) {
	day, _, err := s.bounds()
	if err != nil {
		return orgfacts.Period{}, err
	}
	// 其他雇佣继续沿用本身的任职依据。
	if a.TenantID != s.Tenant || a.Employment != s.Employment {
		return a.Period, nil
	}
	if !slices.Contains([]string{"PRIMARY", "PART_TIME", "SECONDMENT"}, a.Kind) || !validWindow(a.Period) || a.Kind == "SECONDMENT" && a.Period.Until == "" {
		return orgfacts.Period{}, orgfacts.ErrInvalid
	}
	// 截止后才开始的任职属于未解冲突，不能制造一段空记录。
	p := a.Period
	if p.From >= day.Until {
		return orgfacts.Period{}, orgfacts.ErrConflict
	}
	if p.Until == "" || p.Until > day.Until {
		p.Until = day.Until
	}
	return p, nil
}
