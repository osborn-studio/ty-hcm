// 改期只核本公司、账套和入职业务的实际改写日期，沿用业务自然日半开期间。
package service

import (
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// ArrivalLock 配置端核过的锁定分段和双人核准凭据，不能从客户端直接传入。
type ArrivalLock struct {
	Tenant    int64     // 企业
	Book      int64     // 账套
	Company   string    // 法定雇主
	Business  string    // 适用业务
	First     string    // 锁定首日
	Last      string    // 锁定末日，含当天
	ID        int64     // 锁定编号
	Edition   int64     // 锁定版
	Proof     int64     // 双人核准依据
	State     string    // 当前有效、待核或正在纠正
	Effective time.Time // 启用时刻
}

// ArrivalLockHit 独立记录每段交集，不能只留最早的一段。
type ArrivalLockHit struct {
	Basis   ArrivalLock     // 原版及其启用时刻
	Overlap orgfacts.Period // 实际受影响期间
}

// ArrivalVacancy 委托编制侧只读查询整段缺额日，无法核清时返回否。
type ArrivalVacancy func(ArrivalKey, orgfacts.Period) ([]string, bool)

// ArrivalDates 由同一次锁内重查装配，受理时按当前有效指令和版本比对。
type ArrivalDates struct {
	Key      ArrivalKey     // 现行指令
	Expected int64          // 本次预期版本
	Day      string         // 申请新日
	Known    bool           // 已读齐有关锁段，空集合也须明确核准
	Locks    []ArrivalLock  // 相关配置
	Vacancy  ArrivalVacancy // 仅查新增日期
}

// ArrivalDateResult 只在具备送审条件时给出新增期间，结果自身没有写权限。
type ArrivalDateResult struct {
	Action  string           // 当前应走的步骤
	Hits    []ArrivalLockHit // 锁依据及交集
	Missing []string         // 缺额日
	Extra   orgfacts.Period  // 送审需另占的整段日期
}

// matches 启锁与送审按同一业务范围取交集。
func (l ArrivalLock) matches(s ArrivalScope) bool {
	return l.Tenant == s.Tenant && l.Book == s.Book && l.Company == s.Company && (l.Business == "PER_ENTRY" || l.Business == "ENTRY" || l.Business == "PER")
}

// period 锁配置必须包括首尾和启用时刻。没有核准记录不能作已锁结论。
func (l ArrivalLock) period() (orgfacts.Period, bool) {
	if l.First == "" || l.Last == "" || l.Effective.IsZero() || l.ID <= 0 || l.Edition <= 0 || l.Proof <= 0 {
		return orgfacts.Period{}, false
	}
	p, err := per.BusinessPeriod(l.First, l.Last)
	return p, err == nil
}

// BeforeActivation 仅判断本单是否阻止启用。改期未批只保护原单，批准后两份依据都要保护。
func (l ArrivalLock) BeforeActivation(v ArrivalCase, proposed string) string {
	if !v.Key.valid() || v.Now.IsZero() || v.Version <= 0 {
		return "WAIT"
	}
	if !l.matches(v.Key.Scope) {
		return "CLEAR"
	}
	if v.unresolved() {
		return "QUERY"
	}
	// 已批准但还未必写入的新日期也不得被截断。
	first, ok := v.protectedStart(proposed)
	span, valid := l.period()
	if !v.Approved || !valid || !ok || l.State != "ACTIVE" || l.Effective.After(v.Now) {
		return "WAIT"
	}
	return activationConflict(first, span)
}

// activationConflict 入职的受保护期间从获准第一日起连续有效。
func activationConflict(first string, span orgfacts.Period) string {
	if first >= span.Until {
		return "CLEAR"
	}
	return "REJECT"
}

// protectedStart 已落实新日的原指令直接使用有效日，未落实的关联批准取较早日。
func (v ArrivalCase) protectedStart(proposed string) (string, bool) {
	if v.Execution != "READY" && v.Execution != "BLOCKED" {
		return "", false
	}
	switch v.Change {
	case "NONE", "APPROVING":
		return v.Key.Day, true
	case "APPROVED":
		_, err := per.BusinessPeriod(proposed, "")
		return min(v.Key.Day, proposed), err == nil && proposed != v.Key.Day
	default:
		return "", false
	}
}

// affected 早到增加的日期到原日前一日止，晚到核原日至新日含首尾。
func (d ArrivalDates) affected() (orgfacts.Period, bool) {
	if d.Day == d.Key.Day {
		return orgfacts.Period{}, false
	}
	p, err := per.BusinessPeriod(min(d.Day, d.Key.Day), max(d.Day, d.Key.Day))
	if d.Day < d.Key.Day {
		p.Until = d.Key.Day
	}
	return p, err == nil
}

// assess 同次读取全部锁段和缺额，记录所有原因，任何一日条件不足均不产生部分占用。
func (d ArrivalDates) assess(v ArrivalCase) ArrivalDateResult {
	p, ok := d.affected()
	if !ok || !d.Key.valid() || d.Key != v.Key || d.Expected != v.Version || v.Version <= 0 || v.Now.IsZero() {
		return ArrivalDateResult{Action: "DENY"}
	}
	result := ArrivalDateResult{Action: "REVIEW"}
	result.checkLocks(d, p, v.Now)
	if d.Day < d.Key.Day {
		result.checkVacancy(d, p)
	}
	return result
}

// checkLocks 待核或更正中的依据一律等待核清，不能据以终止。
func (r *ArrivalDateResult) checkLocks(d ArrivalDates, p orgfacts.Period, now time.Time) {
	if !d.Known {
		r.Action = "WAIT_LOCK"
		return
	}
	for _, l := range d.Locks {
		if !l.matches(d.Key.Scope) {
			continue
		}
		r.addLock(l, p, now)
	}
}

// addLock 保存实际改写部分，并区分确认锁定和待核更正。
func (r *ArrivalDateResult) addLock(l ArrivalLock, p orgfacts.Period, now time.Time) {
	a, ok := l.period()
	if !ok {
		r.Action = "WAIT_LOCK"
		return
	}
	if l.Effective.After(now) || a.From >= p.Until || a.Until <= p.From {
		return
	}
	// 依据待核的优先级高于已查明的单项锁定。
	hit := orgfacts.Period{From: max(p.From, a.From), Until: min(p.Until, a.Until)}
	r.Hits = append(r.Hits, ArrivalLockHit{Basis: l, Overlap: hit})
	if l.State != "ACTIVE" {
		r.Action = "WAIT_LOCK"
	} else if r.Action == "REVIEW" {
		r.Action = "BLOCKED"
	}
}

// checkVacancy 阻碍并存时保留缺额明细，只有本次完整新增期间可参与送审。
func (r *ArrivalDateResult) checkVacancy(d ArrivalDates, p orgfacts.Period) {
	var days []string
	var ok bool
	if d.Vacancy != nil {
		days, ok = d.Vacancy(d.Key, p)
	}
	if ok {
		r.Missing = slices.Clone(days)
	}
	// 同时有锁和缺额时保留两项依据。
	if r.Action != "REVIEW" {
		return
	}
	if !ok || len(days) > 0 {
		r.Action = "WAIT_SEATS"
		return
	}
	r.Extra = p
}
