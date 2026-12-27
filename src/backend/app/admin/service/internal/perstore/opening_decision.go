// 在办、退组及重派只输出内部信号，办理人是否能看冲突明细另行逐项核权。
package perstore

import (
	"errors"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// OpeningDecision 只能交给持锁方在原命令下处理。
type OpeningDecision struct {
	Recheck []string    // 仅核号事务可用的受影响公司
	Group   int64       // 只处理这一人组
	Action  string      // 原结果回读、重派、退组、暂停或整组采用
	Plan    OpeningPlan // 仅采用时有差额
}

// errOpeningUnknown 未明结果不能当成已确认未写入。
var errOpeningUnknown = errors.New("先回查名单相关结果")

// Reserve 送核及写入均重读全部在办。各公司都使用同一个组号。
func (g OpeningGroup) Reserve() ([]per.Matter, error) {
	_, guards, err := g.prepare()
	return guards, err
}

// guards 任意公司未明均先查证，不根据文件顺序提前退组。
func (g OpeningGroup) guards(work map[string]OpeningWork) ([]per.Matter, error) {
	result := make([]per.Matter, 0, len(g.Rows))
	var denied error
	for _, r := range g.Rows {
		w := work[r.Area.Company]
		a := g.matter(r, w)
		// 整组都查，任一行结果未明优先。
		if err := g.guard(a, w); err != nil {
			denied = err
		}
		if errors.Is(denied, errOpeningUnknown) {
			return nil, denied
		}
		result = append(result, a)
	}
	if denied != nil {
		return nil, denied
	}
	return result, nil
}

// matter 只用工作原号补缺时，冲突从当前在职范围核起。
func (g OpeningGroup) matter(r OpeningRow, w OpeningWork) per.Matter {
	start := r.Enabled
	if w.Work > 0 {
		start = g.Day
	}
	return per.Matter{Kind: "ROSTER", ID: g.Current.Group, Stage: "PENDING", Tenant: g.Review.Tenant, Subject: r.Person,
		Company: r.Area.Company, Period: orgfacts.Period{From: start}, SameNumber: w.Work > 0}
}

// guard 同一公司已有第二份工作时，不能仅凭第一份工作原号放行。
func (g OpeningGroup) guard(a per.Matter, w OpeningWork) error {
	if _, err := per.CheckMatters(a, nil); err != nil {
		return err
	}
	// 有多种冲突时先回查未明结果。
	var blocked error
	for _, m := range g.Matters {
		if _, err := per.CheckMatters(a, []per.Matter{m}); err != nil {
			if m.Stage == "UNKNOWN" {
				return errOpeningUnknown
			}
			blocked = err
		}
		if a.SameNumber && g.otherWork(m, w) {
			blocked = orgfacts.ErrConflict
		}
	}
	return blocked
}

// otherWork 现职同号例外仅适用于同一份工作，不影响已经结束的历史。
func (g OpeningGroup) otherWork(m per.Matter, w OpeningWork) bool {
	return m.Kind == "WORK" && m.Stage == "EFFECTIVE" && m.Subject == g.Review.Person && m.Tenant == g.Review.Tenant &&
		m.Company == w.Area.Company && m.ID != w.Work && (m.Period.Until == "" || m.Period.Until > g.Day)
}

// Decide 只接受原组回查给出的状态。已采用组不回滚、不补造新记录。
func (g OpeningGroup) Decide(status, verdict string) OpeningDecision {
	d := OpeningDecision{Group: g.Current.Group, Action: "STOP"}
	switch status {
	case "UNKNOWN":
		d.Action = "QUERY"
	case "APPLIED":
		d.Action = "READ"
	case "FAILED":
		d.Action = "RETURN"
	case "ACCEPTED":
		// 只有已明确受理才核本次独立意见。
		return g.reviewed(d, verdict)
	}
	return d
}

// reviewed 缺核对人重派，本人申报、资料变化和冲突均不能采用其他行。
func (g OpeningGroup) reviewed(d OpeningDecision, verdict string) OpeningDecision {
	if verdict != "PASS" && verdict != "RETURN" {
		return d
	}
	// 每次重读资格和在办，不能复用上次建议。
	plan, err := g.Plan()
	switch {
	case errors.Is(err, errOpeningUnknown):
		d.Action = "QUERY"
	case errors.Is(err, errOpeningChecker):
		d.Action = "REASSIGN"
	case err != nil || verdict == "RETURN":
		d.Action = "RETURN"
	default:
		d.Action, d.Plan = "APPLY", plan
	}
	return d
}
