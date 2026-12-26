// 统一在企业锁内对照全部在办单、历史工作及有效支援，账套不作为隔离键。
package per

import "go-wind-admin/app/admin/service/internal/orgfacts"

// Matter 表示经服务端归根的办理范围，工作和支援使用实际有效期间。
type Matter struct {
	Tenant        int64           // 企业
	Subject       string          // 自然人根或在办登记
	ID            int64           // 原单或事实号
	Kind          string          // 单据动作或工作事实
	Stage         string          // 在办阶段或已生效事实
	Company       string          // 实际公司，调动时为调出方
	Target        string          // 跨公司调入方
	Period        orgfacts.Period // 受影响业务期间，恢复取原截止次日起拟补回的日期
	SameNumber    bool            // 按原工作原号补缺
	Other         string          // 合并或拆回涉及的另一根
	Parent        int64           // 关联动作所对应的原单
	ChangesShared bool            // 恢复会改变其他公司送审依据
	LateMatch     bool            // 已发入职后才识别出名单同人
	GroupChange   bool            // 更换工资组
	UnitChange    bool            // 更换工资单位或币种
	CutsParent    bool            // 变动会切断对应派出段
	Segment       string          // 本次结束的段号
	ParentSegment string          // 实际派出段号
	Visible       bool            // 当前操作人可以查看本单
}

// MatterResult 只提供获权查看的冲突定位。
type MatterResult struct {
	CaseID       int64   // 对方原单
	ReturnGroups []int64 // 当前获权查看的名单组，不能作为办理全集
	Recheck      bool    // 先补核现状，禁止沿用旧资料送审
	Day          string  // 涉及日期
}

// active 退回和撤回的入职仍有原申请，未提交的草稿不占。
func (a Matter) active() bool {
	switch a.Stage {
	case "ISSUED", "RETURNED", "WITHDRAWN":
		return a.Kind == "ENTRY"
	case "EFFECTIVE":
		return a.Kind == "WORK" || a.Kind == "SUPPORT" || a.Kind == "RESTORE" || a.Kind == "ROSTER"
	case "PENDING", "APPROVED", "BLOCKED", "UNKNOWN":
		return true
	default:
		return false
	}
}

// valid 禁止无法识别的单据被当作已解除。
func (a Matter) valid() bool {
	switch a.Stage {
	case "DRAFT", "ISSUED", "RETURNED", "WITHDRAWN", "PENDING", "APPROVED", "BLOCKED", "UNKNOWN", "CLOSED", "EFFECTIVE":
	default:
		return false
	}
	if a.ID <= 0 || a.Tenant <= 0 || a.Subject == "" {
		return false
	}
	// 不为企业共用事项伪造公司和日期。
	if a.merge() {
		return a.Other != "" && a.Other != a.Subject
	}
	if a.Kind == "PROFILE" {
		return true
	}
	return a.validCompany()
}

// validCompany 调入须明确两个不同公司。
func (a Matter) validCompany() bool {
	if a.Kind == "RESTORE" && a.Period.From == a.Period.Until {
		// 已核实无需补回日期时保留其他在办限制，未知日期仍拒绝。
		_, err := parseDay(a.Period.From)
		return a.Company != "" && err == nil
	}
	if a.Company == "" || !validWindow(a.Period) {
		return false
	}
	// 有实际期间时按各类申请区分办理公司。
	switch a.Kind {
	case "TRANSFER":
		return a.Target != "" && a.Target != a.Company
	case "ENTRY", "ENTRY_DATE", "ENTRY_EXEC", "ENTRY_RESUME", "ENTRY_CLOSE", "ROSTER", "RESTORE", "EXIT", "EXIT_DATE", "EXIT_REPLACE", "EXIT_CONFIRM", "WORK":
		return true
	default:
		return a.move() && (a.Kind != "SUPPORT" || a.Period.Until != "")
	}
}

// CheckMatters 发单、送审、确认及续办都在最新全量快照中复查。
func CheckMatters(a Matter, rows []Matter) (MatterResult, error) {
	result, _, err := PlanMatterReturns(a, rows)
	return result, err
}

// matterCheck 退回指令不依赖查看范围，内部处理完成后仅返回获权结果。
type matterCheck struct {
	MatterResult         // 可见定位
	groups       []int64 // 同事务完整退组清单
}

// PlanMatterReturns 第二个返回值仅供服务端同事务执行，遇到任何其他冲突整批取消。
func PlanMatterReturns(a Matter, rows []Matter) (MatterResult, []int64, error) {
	var result matterCheck
	if !a.valid() {
		return MatterResult{}, nil, orgfacts.ErrInvalid
	}
	// 同根事项不能按账套或可见性预先裁剪。
	for _, b := range rows {
		if !b.valid() {
			return MatterResult{}, nil, orgfacts.ErrInvalid
		}
		if !a.related(b) || a.origin(b) || b.origin(a) {
			continue
		}
		if result.conflict(a, b) {
			return b.blocked(a.Period.From), nil, orgfacts.ErrConflict
		}
	}
	return result.MatterResult, result.groups, nil
}

// entry 包括重入及改期，均沿用根单限制。
func (a Matter) entry() bool {
	return a.Kind == "ENTRY" || a.Kind == "ENTRY_DATE" || a.Kind == "ENTRY_CLOSE" || a.Kind == "ENTRY_EXEC" || a.Kind == "ENTRY_RESUME"
}

// exit 包括未确认离职、关联改动和离职后更正。
func (a Matter) exit() bool {
	return a.Kind == "EXIT" || a.Kind == "EXIT_DATE" || a.Kind == "EXIT_REPLACE" || a.Kind == "EXIT_CONFIRM" || a.Kind == "RESTORE"
}

// blocks 矩阵两侧各执行一次，无须按提交顺序复制规则。
func (a Matter) blocks(b Matter) bool {
	if a.merge() && b.Stage != "EFFECTIVE" || a.profileConflict(b) || a.moveConflict(b) {
		return true
	}
	same := a.Company == b.Company
	// 已有入职与任一公司的名单及另一入职互斥。
	if a.entry() {
		return b.entry() || b.Kind == "ROSTER" || same && b.exit()
	}
	if a.Kind == "TRANSFER" {
		return a.transferConflict(b)
	}
	if a.Kind == "WORK" && same {
		return a.workConflict(b)
	}
	return same && a.exit() && (b.exit() || b.Kind == "ROSTER")
}

// transferConflict 接收方检查重叠历史，调出方同时核在办离职。
func (a Matter) transferConflict(b Matter) bool {
	if b.Kind == "TRANSFER" {
		return a.Target == b.Target || a.Company == b.Company || a.Target == b.Company
	}
	if a.Target != b.Company {
		return a.Company == b.Company && b.exit()
	}
	return b.entry() || b.Kind == "ROSTER" || b.exit() || b.Kind == "WORK" && intersectsWindow(a.Period, b.Period)
}

// workConflict 恢复仅比较原截止次日起拟补回的半开区间，原工作的已生效部分不在内。
func (a Matter) workConflict(b Matter) bool {
	if b.Kind == "RESTORE" {
		return b.Period.From != b.Period.Until && intersectsWindow(a.Period, b.Period)
	}
	return (b.entry() || b.Kind == "ROSTER" && !b.SameNumber) && intersectsWindow(a.Period, b.Period)
}
