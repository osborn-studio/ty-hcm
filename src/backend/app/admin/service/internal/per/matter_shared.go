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
func (r *matterCheck) conflict(a, b Matter) bool {
	// 办成的流程仅提示按现状复核，实际的工作或支援必须作为独立事实参与。
	if b.finishedProcess() || a.finishedProcess() {
		if a.entry() && b.finishedProcess() && (b.recoveryImpact(a) || b.Kind == "ROSTER" && b.LateMatch) {
			r.Recheck = true
		}
		return false
	}
	// 未明记录先回查，只有核清未写入的名单组允许退回。
	if a.entry() && b.Kind == "ROSTER" && b.LateMatch && b.Stage == "PENDING" {
		r.returnGroup(b)
		return false
	}
	return a.recoveryImpact(b) || a.blocks(b) || b.blocks(a)
}

// recoveryImpact 只在恢复影响另一家公司已冻结的送审依据时拦恢复。
func (a Matter) recoveryImpact(b Matter) bool {
	return a.Kind == "RESTORE" && a.ChangesShared && a.Company != b.Company && b.entry() &&
		b.Stage != "ISSUED" && b.Stage != "RETURNED" && b.Stage != "WITHDRAWN"
}

// finishedProcess 名单和恢复均在流程结束后释放在办限制。
func (a Matter) finishedProcess() bool {
	return a.Stage == "EFFECTIVE" && (a.Kind == "ROSTER" || a.Kind == "RESTORE")
}

// returnGroup 完整退组信号与可见列表各自去重，不从显示结果反推事务办理范围。
func (r *matterCheck) returnGroup(b Matter) {
	if !slices.Contains(r.groups, b.ID) {
		r.groups = append(r.groups, b.ID)
	}
	if b.Visible && !slices.Contains(r.ReturnGroups, b.ID) {
		r.ReturnGroups = append(r.ReturnGroups, b.ID)
	}
}
