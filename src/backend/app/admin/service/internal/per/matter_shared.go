// 企业级共用资料、原单关联和名单退回优先级。
package per

import "slices"

// merge 合并与拆回按两根全部未结事项核对。
func (a Matter) merge() bool { return a.Kind == "MERGE" || a.Kind == "SPLIT" }

// related 归根后的任一方相同就要检查，禁止把不同企业的对象串在一起。
func (a Matter) related(b Matter) bool {
	if a.Tenant != b.Tenant || !a.active() || !b.active() {
		return false
	}
	return a.Subject == b.Subject || a.merge() && (a.Other == b.Subject || a.Other == b.Other) || b.merge() && a.Subject == b.Other
}

// origin 只排除已核清且允许关联的原单，未知中的原单必须先回查。
func (a Matter) origin(b Matter) bool {
	if a.Company != b.Company || a.Parent != b.ID || b.Stage == "UNKNOWN" {
		return false
	}
	return a.entry() && a.Kind != "ENTRY" && b.Kind == "ENTRY" || a.exit() && a.Kind != "EXIT" && b.Kind == "EXIT"
}

// profileConflict 共用资料与在审入职互斥，填写中仍可通过换版补核。
func (a Matter) profileConflict(b Matter) bool {
	if a.Kind != "PROFILE" {
		return false
	}
	switch b.Kind {
	case "PROFILE", "ROSTER", "TRANSFER", "ENTRY_DATE", "ENTRY_EXEC", "ENTRY_RESUME", "ENTRY_CLOSE":
		return true
	case "ENTRY":
		return b.Stage != "ISSUED" && b.Stage != "RETURNED" && b.Stage != "WITHDRAWN"
	default:
		return false
	}
}

// blocked 冲突详情按当前授权裁剪，隐藏对方号和日期。
func (a Matter) blocked(day string) MatterResult {
	if !a.Visible {
		return MatterResult{}
	}
	return MatterResult{CaseID: a.ID, Day: max(day, a.Period.From)}
}

// conflict 仅有后认同人及外公司恢复存在先后优先级，其余双向复核。
func (r *MatterResult) conflict(a, b Matter) bool {
	if a.entry() && b.Kind == "ROSTER" && b.LateMatch {
		// 留下未明记录，禁止用退回动作抹掉可能已采用的名单。
		if b.Stage == "EFFECTIVE" {
			r.Recheck = true
			return false
		}
		if b.Stage == "PENDING" {
			if !slices.Contains(r.ReturnGroups, b.ID) {
				r.ReturnGroups = append(r.ReturnGroups, b.ID)
			}
			return false
		}
	}
	// 他司恢复先办成则重核，待恢复不能反向挤掉已送审入职。
	if a.entry() && b.recoveryImpact(a) && b.Stage == "EFFECTIVE" {
		r.Recheck = true
	}
	return a.recoveryImpact(b) || a.blocks(b) || b.blocks(a)
}

// recoveryImpact 只在恢复影响另一家公司已冻结的送审依据时拦恢复。
func (a Matter) recoveryImpact(b Matter) bool {
	return a.Kind == "RESTORE" && a.ChangesShared && a.Company != b.Company && b.entry() &&
		b.Stage != "ISSUED" && b.Stage != "RETURNED" && b.Stage != "WITHDRAWN"
}
