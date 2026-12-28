// 跨公司办理按锁内工作、共用资料及入职状态决定补交、失效和恢复先后。
package perstore

import "slices"

// FrozenEntryStages 只把实际送审、待到岗及受阻状态用于办理表查询。
func FrozenEntryStages() []string {
	return []string{"PENDING", "ARRIVAL", "BLOCKED"}
}

// docketStage 兼容服务层的展示名称，数据库与复核判定使用同一组办理状态。
func (k EntryProfile) docketStage() string {
	switch k.Stage {
	case "APPROVING":
		return "PENDING"
	case "APPROVED", "PENDING_ARRIVAL":
		return "ARRIVAL"
	default:
		return k.Stage
	}
}

// ProfileItems 资料与照片分别计入待补项，不包含工资组等后台字段。
type ProfileItems uint16

const (
	NameValue     ProfileItems                                   = 1 << iota // 当前姓名
	PhoneValue                                                               // 手机号
	IDValue                                                                  // 证件类型、号码及期限
	CardValue                                                                // 工资卡整卡
	IDPhoto                                                                  // 证件所需原件
	CardPhoto                                                                // 银行卡照片
	profilePhotos = IDPhoto | CardPhoto                                      // 可在本单补交的原件
	profileValues = NameValue | PhoneValue | IDValue | CardValue             // 在职时只能从详情办理的项目
)

// EntryProfile 从当前资料与上次确认快照比较所得，适用于本人和代录。
type EntryProfile struct {
	Stage            string       // 入职当前步骤
	WasShared        bool         // 旧确认时还有工作
	Shared           bool         // 当前仍有有效工作
	Changed          ProfileItems // 现值、有效期或照片有变
	Missing          ProfileItems // 缺合法现值或可用照片
	PreviousRequired ProfileItems // 尚未解除的原补交项
	Disputed         bool         // 本人有异议
	CardPending      bool         // 有在途核卡
	Recovery         bool         // 本次核对外公司恢复
	RecoveryStale    bool         // 已批恢复依据失效
	CurrentCard      int64        // 现卡资料版号，零表示恢复后待补
}

// EntryPlan 调用方在同一事务合并待补、收回旧确认和受影响核验。
type EntryPlan struct {
	Stage         string       // 下一步或互斥原因
	ReadOnly      bool         // 共用字段只读
	Collect       ProfileItems // 仅供本单的待补项
	Invalidate    ProfileItems // 作废核验的字段
	Reconfirm     bool         // 本人重新确认，代录重新当面核实
	RevokeSession bool         // 须提升账号代次
	MaySubmit     bool         // 仅本项通过，其余入职条件另核
	UseCard       int64        // 恢复只沿用在用版
}

// AllowChange 逐叶掩码检查，严禁夹带未知字段。
func (p EntryPlan) AllowChange(items ProfileItems) bool {
	if items == 0 || items & ^(profileValues|profilePhotos) != 0 {
		return false
	}
	if p.Stage != "FILL" && p.Stage != "SUPPLEMENT" {
		return false
	}
	if p.ReadOnly {
		return items & ^(p.Collect&profilePhotos) == 0
	}
	return p.Stage == "FILL" || items & ^p.Collect == 0
}

// Reconcile 入职已送审与恢复互斥，已审批不得就地换依据。
func (k EntryProfile) Reconcile() EntryPlan {
	if k.Recovery {
		return k.recoveryPlan()
	}
	p := k.differences()
	if slices.Contains(FrozenEntryStages(), k.docketStage()) {
		return k.frozenPlan(p)
	}
	switch k.Stage {
	case "FILL", "VERIFY", "RETURNED", "SUPPLEMENT", "REOPEN":
		return k.openPlan(p)
	default:
		return EntryPlan{Stage: "REJECT"}
	}
}

// frozenPlan 没有变更时保留原步骤，受影响时先撤回或核实。
func (k EntryProfile) frozenPlan(p EntryPlan) EntryPlan {
	stage := k.Stage
	if p.Reconfirm || k.Disputed || k.CardPending {
		stage = "BLOCKED"
		if k.docketStage() == "PENDING" {
			stage = "RETURN_FIRST"
		}
	}
	return EntryPlan{Stage: stage, ReadOnly: true, RevokeSession: p.RevokeSession}
}

// differences 仅使相关核验失效，姓名与证件、持卡人联动。
func (k EntryProfile) differences() EntryPlan {
	p := EntryPlan{Stage: k.Stage, ReadOnly: k.Shared, Collect: k.Missing | k.PreviousRequired, Invalidate: k.Changed}
	if k.Changed&NameValue != 0 {
		p.Invalidate |= IDValue | CardValue
	}
	if k.Changed&IDPhoto != 0 {
		p.Invalidate |= IDValue
	}
	if k.Changed&CardPhoto != 0 {
		p.Invalidate |= CardValue
	}
	return k.confirmation(p)
}

// confirmation 跨越最后一份有效工作时不能带入旧确认。
func (k EntryProfile) confirmation(p EntryPlan) EntryPlan {
	if k.WasShared != k.Shared || k.Stage == "REOPEN" {
		p.Invalidate |= profileValues | profilePhotos
	}
	p.RevokeSession = k.WasShared && !k.Shared
	if p.RevokeSession {
		p.Collect |= profilePhotos
	}
	p.Reconfirm = p.Invalidate != 0 || p.Collect != 0
	return p
}

// openPlan 缺号码转详情办理，缺图片仅在当前入职单补，重开不搬旧核验。
func (k EntryProfile) openPlan(p EntryPlan) EntryPlan {
	if k.Shared {
		if k.Missing&profileValues != 0 {
			return EntryPlan{Stage: "PROFILE_REQUIRED", ReadOnly: true, Reconfirm: true}
		}
		p.Collect &= profilePhotos
	}
	// 重开重新确认，原待核结论不得带入。
	if k.Stage == "REOPEN" {
		p.Stage = "VERIFY"
		if p.Collect != 0 || p.RevokeSession {
			p.Stage = "FILL"
		}
	} else if p.Reconfirm && k.Stage != "FILL" {
		p.Stage = "SUPPLEMENT"
	}
	// 只判本人资料这一项，不能替代提交时其余检查。
	p.MaySubmit = (p.Stage == "VERIFY" || p.Stage == "RETURNED") && !p.Reconfirm && !k.Disputed && !k.CardPending
	return p
}

// recoveryPlan 先送审的入职优先，恢复只能确认现卡，不能写回旧值。
func (k EntryProfile) recoveryPlan() EntryPlan {
	if slices.Contains(FrozenEntryStages(), k.docketStage()) {
		return EntryPlan{Stage: "HOLD_RECOVERY"}
	}
	switch k.Stage {
	case "FILL", "SUPPLEMENT", "VERIFY", "RETURNED", "REOPEN", "NONE", "COMPLETED", "CANCELLED":
		if k.RecoveryStale || k.CurrentCard < 0 {
			return EntryPlan{Stage: "BLOCK_RECOVERY"}
		}
		return EntryPlan{Stage: "RECHECK", UseCard: k.CurrentCard, ReadOnly: true}
	default:
		return EntryPlan{Stage: "REJECT"}
	}
}
