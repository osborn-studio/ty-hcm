// 只从同一雇佣与原单锁内的事实判定确认范围，交接未结不推迟停权和离职。
package perstore

import (
	"time"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exitConfirmation 绑定当次操作看到的有效安排和原执行版本。
type exitConfirmation struct {
	source  exitSource // 当前修订及对应雇佣和截止代次。
	signer  exitParty  // 锁内已核验操作范围的确认人。
	version int64      // 原指令的期望版本。
}

// exitCutReceipt 是已核实适用本次截止的停权结果，替代沿用已办凭据。
type exitCutReceipt struct {
	arrangement per.ExitArrangement // 本次查证所对应的有效安排。
	at          time.Time           // 实际完成时间，不随补办追改。
	ref         string              // 到期处理结果的受控引用。
}

// exitConfirmationView 使用已批量加载的工作、任职、执行和实占快照。
type exitConfirmationView struct {
	duty        exitDuty                                                 // 当前提交人、原绑定和在途事项。
	cut         exitCutReceipt                                           // 已补查的截止结果，不再次撤权或结束登录。
	execution   flow.Execution                                           // 原执行指令及其状态。
	assignments []orgfacts.Assignment                                    // 按人员加载的当前及历史段。
	occupied    func(orgfacts.Assignment, orgfacts.Period) (bool, error) // 对已加载的编制明细查退额区间内是否仍有实占。
}

// exitConfirmationPlan 仅交由持有原锁的调用方整笔应用。真实单位、免占和已退明细由编制侧核算。
type exitConfirmationPlan struct {
	confirmed per.ExitArrangement        // 确认后的同一修订。
	at        time.Time                  // 实际办理时间。
	until     string                     // 雇佣首个失效日，同时作为清除起算日。
	cut       exitCutReceipt             // 实际停权凭据。
	ends      map[string]orgfacts.Period // 确需缩短的任职段及其最终期间。
	release   map[string]orgfacts.Period // 有实占的岗位及可退范围，只退与实际单位相交的部分。
}

// plan 重放应先查原命令回执。不同命令锁内重读已确认安排时不能再次释放。
func (q exitConfirmation) plan(v exitConfirmationView) (exitConfirmationPlan, error) {
	if !v.duty.canConfirm(q.source, q.signer) || !q.ready(v) {
		return exitConfirmationPlan{}, roles.ErrConflict
	}
	// 由当地截止日计算，迟办不改变实际工作期间。
	s := q.source.arrangement
	status, err := s.At(v.duty.at)
	if err != nil {
		return exitConfirmationPlan{}, err
	}
	p := exitConfirmationPlan{confirmed: s, until: status.Until, at: v.duty.at, cut: v.cut,
		ends: make(map[string]orgfacts.Period), release: make(map[string]orgfacts.Period)}
	// 全部任职和单位都能核清才返回可写结果。
	if err = p.collect(v); err != nil {
		return exitConfirmationPlan{}, err
	}
	p.confirmed.State = "CONFIRMED"
	return p, nil
}

// ready 复用执行状态和版本校验，判定可进入本次尝试，不在此登记尝试或投递。
func (q exitConfirmation) ready(v exitConfirmationView) bool {
	if v.cut.arrangement != q.source.arrangement || v.cut.at.IsZero() || v.cut.at.After(v.duty.at) || !per.TermReference(v.cut.ref) {
		return false
	}
	// 仅原离职的同一条指令可办理。
	if v.execution.Identity != q.source.effect || q.source.effect.HandlerCode != "PER_TERM" || v.occupied == nil {
		return false
	}
	c := flow.Command{Action: "DISPATCH", ExpectedVersion: q.version, At: v.duty.at, Authorized: q.signer.authorized,
		Eligible: v.duty.entitlement == "ACTIVE", InitiatorKey: q.source.submitter.PersonKey}
	next, err := flow.Execute(v.execution, c)
	return err == nil && next.State == "CHECKING"
}

// collect 同一工作末日必须恰有一段主岗。其他雇佣及复聘另建的工作不受影响。
func (p *exitConfirmationPlan) collect(v exitConfirmationView) error {
	seen, primary := make(map[string]bool), 0
	for _, a := range v.assignments {
		// 同人其他公司和复聘工作保留自己的期间。
		if a.TenantID != p.confirmed.Tenant || a.Employment != p.confirmed.Employment {
			continue
		}
		// 只接受核实了归属和来源版本的真实段，不把重复输入当作两个名额。
		if a.Person != v.duty.current.employee || a.Revision < 1 || !keys(a.Segment) || seen[a.Segment] {
			return roles.ErrConflict
		}
		seen[a.Segment] = true
		// 截止当天必须仍有主岗。
		if a.Kind == "PRIMARY" && (a.Period.Until == "" || a.Period.Until >= p.until) {
			primary++
		}
		// 已经自然结束的段也要按批准截止核对历史。
		if err := p.closeSegment(v, a); err != nil {
			return err
		}
	}
	if primary != 1 {
		return roles.ErrConflict
	}
	return nil
}

// closeSegment 支援不占编制。日期需要回溯也不能重退早已释放的单位。
func (p *exitConfirmationPlan) closeSegment(v exitConfirmationView, a orgfacts.Assignment) error {
	keep, err := p.confirmed.EffectivePeriod(a)
	if err != nil || keep == a.Period {
		return err
	}
	// 支援只缩短任职期间，不计入原岗位的退额。
	p.ends[a.Segment] = keep
	if a.Kind == "SECONDMENT" {
		return nil
	}
	// 只核对本次减少的右侧期间，空尾表示原岗位长期有效。
	span := orgfacts.Period{From: p.until, Until: a.Period.Until}
	occupied, err := v.occupied(a, span)
	if err != nil {
		return err
	}
	// 免占、已提前退额时不再产生释放意图。
	if occupied {
		p.release[a.Segment] = span
	}
	return nil
}
