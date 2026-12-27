// 异动的锁期必须与实际改写范围相交，日期相交不代表授权或启用已经核准。
package per

import (
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// MoveLock 由规则层按核准版本和最新更正还原，含首尾业务日。
type MoveLock struct {
	Tenant      int64     // 企业
	Book        int64     // 账套
	Company     string    // 真实公司
	Kind        string    // 适用业务
	ID          int64     // 锁定记录
	Version     int64     // 最新核准版
	State       string    // 启用、停用、核实或更正中
	First       string    // 首日
	Last        string    // 末日
	EffectiveAt time.Time // 实际启用时刻
	Maker       string    // 配置人根
	Checker     string    // 核对人根
}

// MoveHit 记录锁批准版本和实际受阻日期，后续关单不得只比对事由文字。
type MoveHit struct {
	ID      int64           // 核准记录
	Version int64           // 最新版
	Area    ActionArea      // 受影响范围
	Period  orgfacts.Period // 必要的改写日期交集
}

// MoveBlock 就同一原批准重读的全部实质阻碍。
type MoveBlock struct {
	Issue       string    // 0017 受阻事由
	Hits        []MoveHit // 逐项锁期依据
	NaturalLast string    // 已过原自然末日
	Pending     bool      // 有尚待核实的原因
}

// ready 确认或核查先发现阻碍时，不能跳过登记受阻直接关单。
func (m MoveCase) ready(f MoveFacts, a MoveAction) (MoveDecision, error) {
	next, err := m.request(f, a)
	if err != nil {
		return MoveDecision{}, err
	}
	// 待生效原单取消不改写锁期。只有确认或主动核查先登记受阻，未决取消才失效。
	if a.Action == "PROPOSE" || a.Action == "CANCEL" {
		f.Locks = nil
	}
	block, err := m.obstacles(f)
	if err != nil {
		return MoveDecision{}, err
	}
	// 未启用或暂时待核不是永久阻碍。
	if block.Issue != "" {
		return MoveDecision{Action: "BLOCK", State: "BLOCKED", Block: block, Invalidate: m.pendingID()}, nil
	}
	if block.Pending {
		return MoveDecision{Action: "VERIFY", State: "READY", Pending: m.Pending}, nil
	}
	return next, nil
}

// request 只从待生效进入常规取消、确认或获权状态核查。
func (m MoveCase) request(f MoveFacts, a MoveAction) (MoveDecision, error) {
	switch a.Action {
	case "CONFIRM":
		return m.confirm(f, a)
	case "INSPECT":
		if !m.permits(a.Actor, a.Action, []string{m.Person}) {
			return MoveDecision{}, orgfacts.ErrForbidden
		}
		return MoveDecision{Action: "WAIT", State: "READY", Pending: m.Pending}, nil
	default:
		return m.cancel(a)
	}
}

// obstacles 起止日按原批准，核到期用公司当地日，不填当前日代替原日。
func (m MoveCase) obstacles(f MoveFacts) (MoveBlock, error) {
	day, err := f.day()
	if err != nil {
		return MoveBlock{}, err
	}
	due, err := BusinessPeriod(m.Due, m.Due)
	if err != nil {
		return MoveBlock{}, err
	}
	// 自然止日和锁定依据分别保留。
	var b MoveBlock
	if err = b.natural(m, day); err != nil {
		return MoveBlock{}, err
	}
	return m.checkLocks(f, b, due), nil
}

// checkLocks 必须同时核准选定日和实际变更的全部区间。
func (m MoveCase) checkLocks(f MoveFacts, b MoveBlock, due orgfacts.Period) MoveBlock {
	for _, l := range f.Locks {
		if l.Tenant == m.Current.Tenant && l.Kind == m.Kind && l.State != "DISABLED" {
			b.checkLock(l, m.Changes, due, f.At)
		}
	}
	return b
}

// natural 原止日当天仍可按已提交内容确认，过日只关闭提前结束申请。
func (b *MoveBlock) natural(m MoveCase, day string) error {
	if m.Kind != "END_PART" && m.Kind != "END_SUPPORT" {
		return nil
	}
	if m.Kind == "END_PART" && m.NaturalLast == "" {
		return nil
	}
	if _, err := parseDay(m.NaturalLast); err != nil || m.NaturalLast <= m.Due {
		return orgfacts.ErrInvalid
	}
	// 失效起点是原末日的次日。
	if day > m.NaturalLast {
		b.Issue, b.NaturalLast = "PER_BASIS_INVALID", m.NaturalLast
	}
	return nil
}

// checkLock 每个实际范围按公司、账套独立比对，跨公司任意一边锁定都不能拆单。
func (b *MoveBlock) checkLock(l MoveLock, changes []MoveWindow, due orgfacts.Period, at time.Time) {
	period, err := BusinessPeriod(l.First, l.Last)
	for _, w := range changes {
		if l.Book != w.Area.Book || l.Company != w.Area.Company {
			continue
		}
		if err != nil || l.Last == "" {
			b.Pending = true
			continue
		}
		// 原生效日可能是变更前一天的末日，不能只查退回差额。
		if !periodCovers(w.Period, due) && intersectsWindow(period, due) {
			b.hit(l, MoveWindow{w.Area, due}, at)
		}
		if intersectsWindow(period, w.Period) {
			w.Period = (SeatNeed{Period: w.Period}).intersection(period)
			b.hit(l, w, at)
		}
	}
}

// hit 授权方已核实锁期适用业务及可读权限，本处还需核准双人和真实启用时刻。
func (b *MoveBlock) hit(l MoveLock, w MoveWindow, at time.Time) {
	if l.State != "ACTIVE" || l.ID < 1 || l.Version < 1 || l.EffectiveAt.IsZero() || l.Maker == l.Checker ||
		!independentPerson(l.Maker) || !independentPerson(l.Checker) {
		b.Pending = true
		return
	}
	if l.EffectiveAt.After(at) {
		return
	}
	b.Issue = "PER_PERIOD_LOCK"
	b.Hits = append(b.Hits, MoveHit{l.ID, l.Version, w.Area, w.Period})
}
