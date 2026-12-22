// Package accountwrite 负责企业账号的创建、启停和人员关联写入，全部写入位于调用方事务。
package accountwrite

import (
	"context"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	_ "go-wind-admin/app/admin/service/internal/data/ent/runtime" // 注册底座校验器及默认值。
)

// 受控错误，由调用方映射为统一服务错误。
var (
	ErrInvalid   = errors.New("账号输入或状态不合法")
	ErrForbidden = errors.New("指定的企业、账号或成员不属于本次办理范围")
	ErrConflict  = errors.New("账号状态已变化、登录名重复或版本过期，请重新核对")
)

// Input 一项账号办理的受控输入，企业、人员键和核验记录均由外层受控流程核实后提供。
type Input struct {
	TenantID        uint32    // 账号所属企业
	UserID          uint32    // 平台账号，仅新建时为零
	MembershipID    uint32    // 该账号在本企业的成员，仅新建时为零
	ExpectedVersion int64     // 账号失效版本的期望值，仅新建时为零
	Action          string    // CREATE、DISABLE、ENABLE、BIND、UNBIND 或 REBIND
	Username        string    // 登录名，仅新建时提供
	Realname        string    // 账号显示姓名，仅新建时提供
	PasswordHash    string    // 已生成的 BCrypt 散列，仅新建时提供
	PersonKey       string    // 可信自然人键，仅 BIND 和 REBIND 时提供
	EvidenceRef     string    // 核验记录引用，仅 BIND 和 REBIND 时提供
	At              time.Time // 外层锁内取得的办理时刻
	Admin           FirstLink // 仅限外层已复核的首次关联，零值保持常规清退逻辑
}

// Apply 在调用方事务内办理一项账号动作，成功返回最终账号标识。
// 视图由调用方通过 ctx 提供，本函数不提交、不回滚、不另开事务。
func Apply(ctx context.Context, tx *ent.Tx, in Input) (uint32, error) {
	// 不允许其他动作携带首次关联依据。
	if in.Admin != (FirstLink{}) && in.Action != "BIND" {
		return 0, ErrInvalid
	}
	// 新建与既有账号变更分别遵守各自的输入契约。
	if in.Action == "CREATE" {
		return create(ctx, tx, in)
	}
	// 调用方负责按错误提交或回滚整个事务。
	return change(ctx, tx, in)
}
