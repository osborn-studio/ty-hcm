// 名册人员备注的纯校验、脱敏和调用方事务内条件更新。
package perstore

import (
	"context"
	"errors"
	"math"
	"time"

	// 条件更新复用现有人员实体与补丁规则。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

const (
	// rosterNoteMask 是人员详情唯一允许修改的字段。
	rosterNoteMask = "note"
	// rosterPersonActive 是可经名册修改备注的人员状态。
	rosterPersonActive = "ACTIVE"
)

// RosterNote 是一次已核准人员、企业和字段写权的备注请求。
type RosterNote struct {
	Tenant   int64         // 已核准企业标识
	PersonID int64         // 已核准永久人员标识
	Version  int64         // 页面持有的旧版本
	Mask     string        // 显式字段掩码，仅允许 note
	Patch    per.NotePatch // 备注写值或确认清空补丁
	Writable bool          // 当前身份是否具备备注写权
	Now      time.Time     // 服务端更新时间
}

// Next 复用领域补丁校验计算新备注，任何失败均返回清零结果。
func (n RosterNote) Next(row *ent.HcmPerPerson) (value string, changed bool, err error) {
	// 主体、状态、版本、写权和掩码必须先全部通过。
	if err = n.check(row); err != nil {
		return "", false, err
	}
	old := rosterNoteValue(row)
	// 空掩码和全空补丁是保留原值的无操作读取。
	if n.Mask == "" {
		return old, false, nil
	}
	// 文本长度、占位符、掩码写回和清空确认由同一领域规则校验。
	value, err = noteValue(n.Patch, old, n.Writable)
	if err != nil {
		return "", false, err
	}
	return value, value != old, nil
}

// check 校验备注请求的存储边界、核准主体和显式掩码。
func (n RosterNote) check(row *ent.HcmPerPerson) error {
	// 无效标识、零时刻和版本上限均不能进入持久化。
	if !rosterNoteStored(row) || n.Tenant < 1 || n.PersonID < 1 || n.Version < 1 ||
		n.Version == math.MaxInt64 || n.Now.IsZero() {
		return roles.ErrInvalid
	}
	// 即使无操作也不能借本入口绕过字段写权。
	if !n.Writable {
		return roles.ErrForbidden
	}
	// 本人、本企业、ACTIVE 和旧版本共同限定可修改主体。
	if row.ID != n.PersonID || row.TenantID != n.Tenant || row.Version != n.Version || row.State != rosterPersonActive {
		return roles.ErrConflict
	}
	return n.checkMask()
}

// checkMask 单独核对明确保留、写入和清空的掩码约束。
func (n RosterNote) checkMask() error {
	// 只有空掩码与全空补丁的组合可以保留原值。
	if n.Mask == "" && n.Patch == (per.NotePatch{}) {
		return nil
	}
	// note 掩码必须显式传值，或同时请求清空并确认。
	if n.Mask != rosterNoteMask || (n.Patch.Value == nil && (!n.Patch.Clear || !n.Patch.Confirm)) {
		return roles.ErrInvalid
	}
	return nil
}

// rosterNoteStored 判断人员行是否具备可条件更新的正数标识和版本。
func rosterNoteStored(row *ent.HcmPerPerson) bool {
	return row != nil && row.ID > 0 && row.TenantID > 0 && row.Version > 0 && row.Version < math.MaxInt64
}

// rosterNoteValue 将可空人员备注统一为纯判定使用的字符串原值。
func rosterNoteValue(row *ent.HcmPerPerson) string {
	// NULL 与空文本在无操作结果中都表现为空字符串。
	if row.Note == nil {
		return ""
	}
	return *row.Note
}

// rosterNoteError 将 NotePatch 的领域错误映射到名册存储边界。
func rosterNoteError(err error) error {
	// 保留无写权和非法输入的稳定错误类别。
	if errors.Is(err, orgfacts.ErrForbidden) {
		return roles.ErrForbidden
	}
	if errors.Is(err, orgfacts.ErrInvalid) {
		return roles.ErrInvalid
	}
	return err
}

// Save 在调用方事务内按人员、企业、状态和旧版本更新，不提交、回滚或写审计。
func (n RosterNote) Save(ctx context.Context, tx *ent.Tx, row *ent.HcmPerPerson) (*ent.HcmPerPerson, error) {
	value, changed, err := n.Next(row)
	// 纯判定失败时不触达事务。
	if err != nil {
		return nil, err
	}
	// 同值或清空本就为空的备注不推进版本。
	if !changed {
		return row, nil
	}
	// 实际变更必须由调用方提供事务。
	if tx == nil {
		return nil, roles.ErrInvalid
	}
	saved, err := n.update(tx, row, value).Save(ctx)
	// 条件更新未命中说明主体状态或版本已经变化。
	if ent.IsNotFound(err) {
		return nil, roles.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	return saved, nil
}

// update 只组装人员条件更新，实际执行和事务结局均由调用方控制。
func (n RosterNote) update(tx *ent.Tx, row *ent.HcmPerPerson, value string) *ent.HcmPerPersonUpdateOne {
	update := tx.HcmPerPerson.UpdateOneID(row.ID).Where(hcmperperson.TenantID(n.Tenant),
		hcmperperson.Version(n.Version), hcmperperson.State(rosterPersonActive)).SetVersion(n.Version + 1).SetUpdatedAt(n.Now)
	// 显式清空写 NULL，普通写值保留原文。
	if n.Patch.Clear {
		update.ClearNote()
	} else {
		update.SetNote(value)
	}
	return update
}

// RosterField 按展示模式返回人员字段原文或首字脱敏结果。
func RosterField(value, mode string) string {
	// read 是唯一返回原值的模式。
	if mode == "read" {
		return value
	}
	// 空值和未知模式均不泄露内容。
	if mode != "masked" || value == "" {
		return ""
	}
	chars := []rune(value)
	// 单字没有可保留的首字加后缀形态。
	if len(chars) == 1 {
		return "***"
	}
	return string(chars[:1]) + "***"
}
