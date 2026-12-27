// 按同一公司在办类别和每次变化的影响区间复查异动。
package per

import "go-wind-admin/app/admin/service/internal/orgfacts"

// move 调出按原公司异动，调入另查目标公司。
func (a Matter) move() bool {
	switch a.Kind {
	case "MOVE", "PROMOTE", "TYPE", "PROBATION", "ADD_PART", "END_PART", "PAY", "SUPPORT", "END_SUPPORT", "TRANSFER":
		return true
	default:
		return false
	}
}

// mainChange 调店调岗、晋升和类型变更三类不能并行。
func (a Matter) mainChange() bool {
	return a.Kind == "MOVE" || a.Kind == "PROMOTE" || a.Kind == "TYPE"
}

// moveConflict 同公司工作任一在办异动均挡离职，实际支援按截止日同时结束。
func (a Matter) moveConflict(b Matter) bool {
	if !a.move() || a.Company != b.Company {
		return false
	}
	// 支援在途及有效事实适用不同期间。
	if a.Kind == "SUPPORT" && a.supportConflict(b) {
		return true
	}
	if a.Stage == "EFFECTIVE" || b.Stage == "EFFECTIVE" {
		return false
	}
	// 同类、三类主岗变动和工资变更分别核对。
	if a.Kind == b.Kind || b.exit() || a.mainChange() && b.mainChange() {
		return true
	}
	payConflict := a.Kind == "PAY" && (b.GroupChange || b.UnitChange || b.Kind == "TRANSFER")
	return payConflict || a.typePartConflict(b)
}

// typePartConflict 影响期截到下一次已生效变更，兼岗取其新增或删去的日期。
func (a Matter) typePartConflict(b Matter) bool {
	return a.Kind == "TYPE" && (b.Kind == "ADD_PART" || b.Kind == "END_PART") && intersectsWindow(a.Period, b.Period)
}

// supportConflict 已经实际结束的不挡后续，在途时不得预约切断派出岗位。
func (a Matter) supportConflict(b Matter) bool {
	if a.Stage == "EFFECTIVE" && !intersectsWindow(a.Period, b.Period) {
		return false
	}
	endsParent := b.Kind == "END_PART" && a.ParentSegment != "" && a.ParentSegment == b.Segment
	return b.mainChange() || b.Kind == "TRANSFER" || b.GroupChange || b.CutsParent || endsParent
}

// TypeChangePeriod 按同一工作的实际变更日切出本次期间，不把未来预约当成已生效。
func TypeChangePeriod(work orgfacts.Period, day string, changes []Matter) (orgfacts.Period, error) {
	p := orgfacts.Period{From: day, Until: work.Until}
	if !validWindow(work) || !validWindow(p) || day < work.From {
		return orgfacts.Period{}, orgfacts.ErrInvalid
	}
	return limitTypePeriod(p, changes)
}

// limitTypePeriod 与同一工作的所有类型变更比较，顺序不影响截止。
func limitTypePeriod(p orgfacts.Period, changes []Matter) (orgfacts.Period, error) {
	for _, row := range changes {
		if row.Kind != "TYPE" || !row.valid() {
			return orgfacts.Period{}, orgfacts.ErrInvalid
		}
		// 已退回等失效改动不限制当前影响期。
		if row.Stage != "EFFECTIVE" && !row.active() {
			continue
		}
		if row.Stage != "EFFECTIVE" || row.Period.From == p.From {
			return orgfacts.Period{}, orgfacts.ErrConflict
		}
		// 晚于本次的最近生效日是新边界。
		if row.Period.From > p.From && (p.Until == "" || row.Period.From < p.Until) {
			p.Until = row.Period.From
		}
	}
	return p, nil
}
