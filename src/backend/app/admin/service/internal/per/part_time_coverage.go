// 用工类型按实际生效期间切片，任职与试用历史只读。
package per

import "go-wind-admin/app/admin/service/internal/orgfacts"

// RelationChange 使用同一工作的核准快照，岗位清单含过去、现在与已生效的未来段。
type RelationChange struct {
	MattersComplete bool              // 已查全历史及在办异动
	LockedComplete  bool              // 已查全适用锁期
	Matters         []Matter          // 同一工作历史变更及其他在办单
	Locked          []orgfacts.Period // 当前已启用且适用的锁定期间
	Application     Matter            // 本次变更申请
	Work            orgfacts.Period   // 原工作有效期间
	Kind            string            // 拟变更的用工类型
	Status          string            // 当前转正状态
	Trial           orgfacts.Period   // 原试用期间
	Exemptions      map[string]string // 本次逐岗位来源申请免占的理由
}

// RelationWindow 按有效日确定类型，与岗位类别相互独立。
type RelationWindow struct {
	Period orgfacts.Period // 含起不含止的类型有效期
	Kind   string          // 该期间核准的用工类型
}

// RelationPlan 只输出本次交集，原工作号、入职日和原任职段由上层保留。
type RelationPlan struct {
	Relation RelationWindow  // 新类型期间
	Status   string          // 沿用转正事实
	Trial    orgfacts.Period // 沿用原试用起止
	Needs    []SeatNeed      // 受影响的岗位及免占依据
	Seats    SeatDelta       // 预留、沿用与生效时退还
}

// Plan 先裁剪全部历史及未来岗位，再一次计算整单差额。
func (q RelationChange) Plan(jobs []SeatNeed, limits []SeatLimit, rows []SeatPart) (RelationPlan, error) {
	impact, err := q.impact(jobs)
	if err != nil {
		return RelationPlan{}, err
	}
	needs, err := FullTimeSeats(impact, jobs)
	if err != nil {
		return RelationPlan{}, err
	}
	// 免占申请要覆盖实际相交岗位。
	if !q.applyExemptions(needs) {
		return RelationPlan{}, orgfacts.ErrInvalid
	}
	delta, err := PlanSeats(needs, limits, rows)
	if err != nil {
		return RelationPlan{}, err
	}
	return RelationPlan{Relation: RelationWindow{Period: impact, Kind: q.Kind}, Status: q.Status, Trial: q.Trial, Needs: needs, Seats: delta}, nil
}

// IsKnownRelation 供 0046 用工转换与 0048 跨公司调入共用，只接受首批四种已核准用工类型。
func IsKnownRelation(kind string) bool {
	switch kind {
	case "LABOR", "PART_TIME", "INTERN", "FULL_TIME":
		return true
	default:
		return false
	}
}

// valid 已正式可保留历史试用日期，仍在试用必须有完整的原起止。
func (q RelationChange) valid() bool {
	if !q.Application.valid() || q.Application.Kind != "TYPE" || !IsKnownRelation(q.Kind) {
		return false
	}
	if q.Status != "PROBATION" && q.Status != "REGULAR" {
		return false
	}
	if q.Trial == (orgfacts.Period{}) {
		return q.Status == "REGULAR"
	}
	return validWindow(q.Trial) && q.Trial.Until != ""
}

// applyExemptions 只采纳本次明确申请，不能把旧劳务免占带到新全职。
func (q RelationChange) applyExemptions(needs []SeatNeed) bool {
	seen := make(map[string]bool)
	for i := range needs {
		n := &needs[i]
		n.Labor = q.Kind == "LABOR"
		n.Reason, n.Exempt = q.Exemptions[n.Job]
		if n.Exempt {
			seen[n.Job] = true
		}
	}
	return len(seen) == len(q.Exemptions)
}

// impact 从本次改写首日截到下一次生效变更，整段重验冲突和锁期。
func (q RelationChange) impact(jobs []SeatNeed) (orgfacts.Period, error) {
	// 部分查询结果与未装载都不能用于计算。
	if !q.MattersComplete || !q.LockedComplete {
		return orgfacts.Period{}, orgfacts.ErrMissing
	}
	app := q.Application
	if !q.valid() || !app.active() {
		return orgfacts.Period{}, orgfacts.ErrInvalid
	}
	// 不沿用界面给的结束日期，以同一工作已核事实决定。
	p, err := TypeChangePeriod(q.Work, app.Period.From, q.changes())
	if err != nil {
		return orgfacts.Period{}, err
	}
	app.Period = p
	if _, err = CheckMatters(app, q.Matters); err != nil {
		return orgfacts.Period{}, err
	}
	return p, q.checkPeriod(p, jobs)
}

// checkSeatLocks 按当地日核对改写期间，不能只看申请日。
func checkSeatLocks(p orgfacts.Period, locked []orgfacts.Period) error {
	for _, row := range locked {
		if !validWindow(row) {
			return orgfacts.ErrInvalid
		}
		if intersectsWindow(p, row) {
			return orgfacts.ErrConflict
		}
	}
	return nil
}

// SeatExemption 兼岗仅在明确申请期间内按核准劳务理由免占。
type SeatExemption struct {
	Period orgfacts.Period // 拟免占日
	Reason string          // 批准依据
}

// PartTimeSeats 反向补加兼岗，整段免占或分期申请只能选一种。
func PartTimeSeats(job SeatNeed, terms []RelationWindow, exempt []SeatExemption) ([]SeatNeed, error) {
	if job.Kind != "PART_TIME" || job.Exempt && len(exempt) > 0 || !job.Exempt && job.Reason != "" {
		return nil, orgfacts.ErrInvalid
	}
	periods, err := partPeriods(job.Period, terms, exempt)
	if err != nil {
		return nil, err
	}
	// 不把兼岗的起始用工类型外推到后续各日。
	var needs []SeatNeed
	for _, p := range periods {
		n := job
		n.Period, n.Scope = p, orgfacts.Period{}
		if err = n.classify(terms, exempt); err != nil {
			return nil, err
		}
		needs = append(needs, n)
	}
	return needs, nil
}

// partPeriods 以用工类型和免占的所有有效边界切段。
func partPeriods(p orgfacts.Period, terms []RelationWindow, exempt []SeatExemption) ([]orgfacts.Period, error) {
	var bounds []orgfacts.Period
	for _, term := range terms {
		bounds = append(bounds, term.Period)
	}
	for _, e := range exempt {
		if !periodCovers(p, e.Period) {
			return nil, orgfacts.ErrInvalid
		}
		bounds = append(bounds, e.Period)
	}
	return timelineParts(p, bounds)
}

// classify 每天只能取到一个核准类型，缺依据不允许按全职猜测。
func (n *SeatNeed) classify(terms []RelationWindow, exempt []SeatExemption) error {
	var kind string
	for _, term := range terms {
		if !periodCovers(term.Period, n.Period) {
			continue
		}
		if kind != "" || !IsKnownRelation(term.Kind) {
			return orgfacts.ErrConflict
		}
		kind = term.Kind
	}
	// 缺失期间阻止整单采用。
	if kind == "" {
		return orgfacts.ErrMissing
	}
	n.Labor = kind == "LABOR"
	return n.authorizeExemption(exempt)
}

// authorizeExemption 拒绝同日多份冲突的免占申请，复用岗位占用规则。
func (n *SeatNeed) authorizeExemption(exempt []SeatExemption) error {
	for _, e := range exempt {
		if !periodCovers(e.Period, n.Period) {
			continue
		}
		if n.Exempt {
			return orgfacts.ErrConflict
		}
		n.Exempt, n.Reason = true, e.Reason
	}
	_, err := n.required()
	return err
}

// changes 只按相同企业、人员及公司下本次工作范围内的类型历史截断。
func (q RelationChange) changes() []Matter {
	app := q.Application
	var changes []Matter
	for _, m := range q.Matters {
		if m.Kind == "TYPE" && app.Tenant == m.Tenant && app.Subject == m.Subject && app.Company == m.Company {
			changes = append(changes, m)
		}
	}
	return changes
}

// checkPeriod 已经生效的支援按任职日核对，不能只检查在办申请。
func (q RelationChange) checkPeriod(p orgfacts.Period, jobs []SeatNeed) error {
	for _, job := range jobs {
		if job.Kind == "SECONDMENT" && intersectsWindow(p, job.Period) {
			return orgfacts.ErrConflict
		}
	}
	return checkSeatLocks(p, q.Locked)
}
