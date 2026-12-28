// 入职改期申请只提出计划或已核实际日期，不改变原执行的生效日。
package service

import "go-wind-admin/app/admin/service/internal/per"

// ArrivalChange 用工类型取原批准，申请只改日期和对应试用安排。
type ArrivalChange struct {
	Dates        ArrivalDates   // 新日及当前锁内依据
	Employment   string         // 已批准的用工类型
	ProbationEnd string         // 拟定试用止日
	NoProbation  bool           // 明确无试用
	Expiry       *ArrivalExpiry // 新日过期时的另行核实
}

// ArrivalExpiry 仅按本次与新日绑定的已保存记录判定，不允许沿用原核验。
type ArrivalExpiry struct {
	Key        ArrivalKey   // 原批准和当前指令代
	Version    int64        // 证件所属资料版
	Day        string       // 重核针对的拟生效日
	Grant      ArrivalGrant // 当前办理人的实时授权
	Check      ItemCheck    // 本次证件核实和通过原因
	Conclusion string       // 本次重核结论 CURRENT 或 EXPIRED
}

// Propose 先查询已有结果，禁止在审期间将计划改期转换成实际查验。
func (c ArrivalChange) Propose(v ArrivalCase, g ArrivalGrant) ArrivalDateResult {
	d := c.Dates
	if !v.permits(g) || d.Key != v.Key || v.Version != d.Expected || !v.proposer(g) {
		return ArrivalDateResult{Action: "DENY"}
	}
	if step := v.pendingProposal(); step != "" {
		return ArrivalDateResult{Action: step}
	}
	p := per.EntryTerms{Employment: c.Employment, Start: d.Day, ProbationEnd: c.ProbationEnd, NoProbation: c.NoProbation}
	if !p.ValidPeriod() || p.Start == v.Key.Day {
		return ArrivalDateResult{Action: "DENY"}
	}
	// 锁或缺额与实际报到类型由核实事实决定，客户不能自行指定。
	result := d.submission(v, g)
	if (result.Action == "ACTUAL" || result.Action == "PLAN") && !c.expiryChecked(v) {
		return ArrivalDateResult{Action: "CHECK_EXPIRY"}
	}
	return result
}

// proposer 已来过即不接受以办理身份提交的计划，只有到岗查验人可以按实办理。
func (v ArrivalCase) proposer(g ArrivalGrant) bool {
	return g.Actor.Arrival || v.noVisit() && g.Role == "HR" && g.Actor.Handle && g.Actor.Stamp() == v.Review.Owner
}

// pendingProposal 关联改期在审时不接受替代申请，关联批准后先核两份结果。
func (v ArrivalCase) pendingProposal() string {
	if v.unresolved() || v.Change == "APPROVED" {
		return "CHECK_RESULTS"
	}
	if v.Change == "APPROVING" {
		return "RETURN_FIRST"
	}
	if !v.Approved || v.Change != "NONE" || v.Execution != "READY" || v.Saved != nil || v.Review.Stage != "ARRIVAL" {
		return "DENY"
	}
	if v.Review.Answer.State != "" || v.Review.ArrivalIssue || !v.Review.DuplicateClear {
		return "DENY"
	}
	// 已查明的号尽先登记受阻，等待重核不能当作号尽。
	return v.numberStep("")
}

// submission 计划改期不形成原执行受阻，已到按实际查验和真实日核定。
func (d ArrivalDates) submission(v ArrivalCase, g ArrivalGrant) ArrivalDateResult {
	if !v.noVisit() {
		result := d.AfterReport(v, g)
		if result.Action == "REVIEW" {
			result.Action = "ACTUAL"
		}
		return result
	}
	// 真未到时改动的只是计划，不能据此关原单。
	result := d.assess(v)
	switch result.Action {
	case "REVIEW":
		result.Action = "PLAN"
	case "BLOCKED":
		result.Action = "WAIT_LOCK"
	}
	return result
}

// expiryChecked 只问该日期是否已有有效结论，新日不晚于原依据日且未过期时沿用原结论。
func (c ArrivalChange) expiryChecked(v ArrivalCase) bool {
	r := v.Review
	// 没有原结论、依据日不明或版本缺失都不能视作已核。
	if r.Version <= 0 || !r.Expiry.validExpiry() {
		return false
	}
	// 新日不晚于原依据日且原结论是没有过期，原结论仍成立，不必重看原件。
	if c.Dates.Day <= r.Expiry.Basis && r.Expiry.State == "CURRENT" {
		return true
	}
	// 更晚或原结论已过期，必须对新日期另有一次有权重核。
	if r.Expiry.Day != c.Dates.Day {
		return false
	}
	e := c.Expiry
	if e == nil || e.Key != v.Key || e.Version != r.Version || e.Day != c.Dates.Day || !v.permits(e.Grant) {
		return false
	}
	return e.validProof(v)
}

// validProof 原通过项、原代次和没有重看原件的办理人都不能放行。
func (e ArrivalExpiry) validProof(v ArrivalCase) bool {
	r := v.Review
	g, p := e.Grant, e.Check
	// 核验人必须是实时获权的 HR，且与本次查看凭据为同一人；不要求改期提交人自己看件。
	if g.Role != "HR" || !g.Actor.Handle || !g.Actor.Original || p.SeenBy != g.Actor.Stamp() {
		return false
	}
	if p.Field != "identity.expiry" || p.Generation <= r.generation(p.Field) || p.At.IsZero() || p.At.After(v.Now) {
		return false
	}
	// 已过期仍通过才必须写明核实情况和原因。
	expired := e.Conclusion == "EXPIRED" || e.Conclusion == "" && r.Expiry.State == "EXPIRED"
	return p.Proof > 0 && p.Proof != r.Results[p.Field].Proof && p.Pass && p.allowed(expired)
}
