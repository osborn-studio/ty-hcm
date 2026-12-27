// 提前结束沿用原申请的最后一天，退额仅发生在获准生效的次日起。
package per

import "go-wind-admin/app/admin/service/internal/orgfacts"

// AdditionalEnd 同一工作的原段和最新核实的锁期。
type AdditionalEnd struct {
	DispatchComplete bool                // 已查全派出支援，含未决及预约
	LockedComplete   bool                // 已查全适用锁期
	Dispatch         []Matter            // 仅含派出支援，其他在办异动由调用方用 CheckMatters 核对
	Segment          orgfacts.Assignment // 当前兼岗或支援段
	Work             orgfacts.Period     // 工作有效期间
	Submitted        string              // 实际首次提交日
	LastDay          string              // 申请保留的最后一天
	Locked           []orgfacts.Period   // 已启用的适用锁定期间
}

// AdditionalEndPlan 只计算当次可采用的变化，不直接释放单位或关闭审批。
type AdditionalEndPlan struct {
	Action  string          // 提交、等待、生效或处置建议
	Period  orgfacts.Period // 获准生效后保留的原任职期间
	Release []SeatPart      // 仅本次应退的原有实占
}

// Plan 调用方重读原结果；未知和已成功结果均不能再次释放。
func (q AdditionalEnd) Plan(today, stage string, occupied []SeatPart) (AdditionalEndPlan, error) {
	// 漏查不能按空集作决定。
	if !q.DispatchComplete || !q.LockedComplete {
		return AdditionalEndPlan{}, orgfacts.ErrMissing
	}
	switch stage {
	case "UNKNOWN":
		return AdditionalEndPlan{Action: "CHECK"}, nil
	case "APPLIED":
		return AdditionalEndPlan{Action: "REPLAY"}, nil
	case "SUBMIT", "PENDING", "APPROVED":
	default:
		return AdditionalEndPlan{}, orgfacts.ErrInvalid
	}
	return q.planCurrent(today, stage, occupied)
}

// planCurrent 不得通过补填提交日将已过的日期当作新申请。
func (q AdditionalEnd) planCurrent(today, stage string, occupied []SeatPart) (AdditionalEndPlan, error) {
	if _, err := parseDay(today); err != nil || today < q.Submitted || stage == "SUBMIT" && today != q.Submitted {
		return AdditionalEndPlan{}, orgfacts.ErrInvalid
	}
	original, keep, err := q.periods()
	if err != nil {
		return AdditionalEndPlan{}, err
	}
	if original == keep {
		return AdditionalEndPlan{Action: "UNCHANGED"}, nil
	}
	return q.evaluate(today, stage, original, keep).check(q, today, occupied)
}

// check 先按原结果和自然终点判断能否继续，再核派出事实。
func (d endDecision) check(q AdditionalEnd, today string, occupied []SeatPart) (AdditionalEndPlan, error) {
	if d.action == "RETURN" || d.action == "VERIFY_TERMINATION" {
		return AdditionalEndPlan{Action: d.action}, nil
	}
	if err := q.checkDispatch(today); err != nil {
		return AdditionalEndPlan{}, err
	}
	return d.apply(q, occupied)
}

// periods 原兼岗没有止日时最多到工作止日，支援必须已有自然止日。
func (q AdditionalEnd) periods() (orgfacts.Period, orgfacts.Period, error) {
	a := q.Segment
	if !q.validSegment() {
		return orgfacts.Period{}, orgfacts.Period{}, orgfacts.ErrInvalid
	}
	if a.Period.Until == "" {
		a.Period.Until = q.Work.Until
	}
	// 只接受提交日仍在原段内的记录。
	request, err := BusinessPeriod(q.Submitted, q.LastDay)
	if err != nil || q.LastDay == "" || !periodCovers(q.Work, a.Period) || !periodCovers(a.Period, request) {
		return orgfacts.Period{}, orgfacts.Period{}, orgfacts.ErrInvalid
	}
	return a.Period, orgfacts.Period{From: a.Period.From, Until: request.Until}, nil
}

// validSegment 不允许从结束入口改变主职或编造无止日支援。
func (q AdditionalEnd) validSegment() bool {
	a := q.Segment
	if a.Segment == "" || !validWindow(q.Work) || !validWindow(a.Period) {
		return false
	}
	return a.Kind == "PART_TIME" || a.Kind == "SECONDMENT" && a.Period.Until != ""
}

// endDecision 保留排他边界，处置路径不返回退额。
type endDecision struct {
	action   string          // 取本次核实阶段对应的动作
	keep     orgfacts.Period // 新任职期间
	original orgfacts.Period // 自然期间
}

// evaluate 仅越过所选日仍可按原日办理，越过自然止日须先核实原结果。
func (q AdditionalEnd) evaluate(today, stage string, original, keep orgfacts.Period) endDecision {
	d := endDecision{action: stage, keep: keep, original: original}
	if original.Until != "" && today >= original.Until {
		d.action = "RETURN"
		if stage == "APPROVED" {
			d.action = "VERIFY_TERMINATION"
		}
	} else if stage == "APPROVED" {
		// 批准尚未到期时只等待选定日。
		d.action = "WAIT"
		if today >= q.LastDay {
			d.action = "APPLY"
		}
	}
	return d
}

// apply 整段核实实际改写日期与末日，支援仅改日期。
func (d endDecision) apply(q AdditionalEnd, rows []SeatPart) (AdditionalEndPlan, error) {
	out := AdditionalEndPlan{Action: d.action}
	affected := orgfacts.Period{From: q.LastDay, Until: d.original.Until}
	if err := checkSeatLocks(affected, q.Locked); err != nil {
		return AdditionalEndPlan{}, err
	}
	if d.action != "APPLY" {
		return out, nil
	}
	// 兼职退原岗实占；支援只返回日期，不动派出额度。
	out.Period = d.keep
	if q.Segment.Kind == "SECONDMENT" {
		return out, nil
	}
	return out.release(q.Segment, affected.Until, rows)
}

// release 只在次日至原自然止日的交集内退实际单位，免占日没有实占。
func (p AdditionalEndPlan) release(a orgfacts.Assignment, until string, rows []SeatPart) (AdditionalEndPlan, error) {
	scope := orgfacts.Period{From: p.Period.Until, Until: until}
	for _, row := range rows {
		if row.Job != a.Segment {
			continue
		}
		if err := p.appendActual(row, scope, a.Quota); err != nil {
			return AdditionalEndPlan{}, err
		}
	}
	// 同岗同日只能退一次。
	if err := seatEdges(make(map[SeatPart]int), p.Release); err != nil {
		return AdditionalEndPlan{}, err
	}
	return p, nil
}

// appendActual 退额保留真实单位和额度，原岗同一日重复占用须核清。
func (p *AdditionalEndPlan) appendActual(row SeatPart, scope orgfacts.Period, quota string) error {
	if !validWindow(row.Period) {
		return orgfacts.ErrInvalid
	}
	if !intersectsWindow(scope, row.Period) {
		return nil
	}
	if row.Quota != quota {
		return orgfacts.ErrConflict
	}
	row.Period = (SeatNeed{Period: scope}).intersection(row.Period)
	p.Release = append(p.Release, row)
	return nil
}

// checkDispatch 仍有派出或在途支援时不得先办兼岗结束。
func (q AdditionalEnd) checkDispatch(today string) error {
	if q.Segment.Kind != "PART_TIME" {
		return nil
	}
	for _, r := range q.Dispatch {
		if r.Kind != "SUPPORT" || !r.valid() || r.ParentSegment == "" {
			return orgfacts.ErrInvalid
		}
		if !r.active() || r.ParentSegment != q.Segment.Segment {
			continue
		}
		// 已经实际结束的支援不再挡住所属兼岗。
		if r.Stage != "EFFECTIVE" || r.Period.Until == "" || r.Period.Until > today {
			return orgfacts.ErrConflict
		}
	}
	return nil
}
