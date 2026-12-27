// 批量确认逐人使用平台账号、登录名、企业及绑定锁，发单适配器只借用本次事务。
package service

import (
	"context"
	"errors"
	"math"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// HireBinding 开户登录名取正式发单准备结果，既有账号取已核实主体。
type HireBinding struct {
	Username string                                                                    // 仅新开户提供，不能信任表格中的登录名
	Related  func(context.Context, *ent.Tx) ([]uint32, error)                          // 按登记和主体在取锁前后两次无副作用查键
	Issuer   func(context.Context, *ent.Tx, roles.AccountSnapshot) (HireIssuer, error) // 锁内核实登记、本人和原组，0034 与行关联共用此事务
}

// LockedHires 复用平台当前会话，一次请求不共享其他经办人的授权。
type LockedHires struct {
	original *hireOriginal                      // 原件受理必须共用本次登记事务
	Store    *roles.Store                       // 平台主库
	Actor    roles.Actor                        // 当前经办人及选账
	Check    directory.ImportRecheck            // 复核选组及原预检权限
	Resolve  func(HireKey) (HireBinding, error) // 仅服务端可为该登记提供开户计划
}

// Recheck 必须批量重验后才向单人事务传递已选行。
func (p LockedHires) Recheck(b directory.ImportPreflight, groups []perstore.ImportGroup) (map[int]bool, error) {
	if p.Store == nil || p.Check == nil || p.Resolve == nil || b.Layout != perfile.HireLayout || len(groups) == 0 {
		return nil, roles.ErrForbidden
	}
	for _, g := range groups {
		if g.Tenant != int64(p.Actor.TenantID) || !g.Hire || len(g.Lines) != 1 {
			return nil, roles.ErrForbidden
		}
	}
	return p.Check(b, groups)
}

// WithRegistration TryWork 从原账号开始调用 LockPersonnel，只有确知已回滚才有界重取。
func (p LockedHires) WithRegistration(ctx context.Context, k HireKey, run func(HireIssuer) error) error {
	if p.Store == nil || p.Resolve == nil || run == nil || k.Group.Tenant != int64(p.Actor.TenantID) || !k.Group.Hire {
		return ErrHireDeclined
	}
	for retry := 0; ; retry++ {
		result, err := p.attempt(ctx, k, run)
		if err != nil {
			return err
		}
		if result.Err == nil {
			return nil
		}
		// 提交失联或不能确认回滚时绝不再发；后续从原登记、原命令回查。
		if result.CommitUnknown || !result.RolledBack {
			return roles.ErrConflict
		}
		if retry >= roles.RetryLimit || !result.Retryable() {
			return hireFailure(result.Err)
		}
	}
}

// prepare 只读取核定的开户计划，重取账号集合时不能复用前次事务。
func (p LockedHires) prepare(k HireKey, run func(HireIssuer) error) (roles.AccountOperation, error) {
	b, err := p.Resolve(k)
	if err != nil {
		return roles.AccountOperation{}, hireFailure(err)
	}
	return b.operation(k, run)
}

// operation 同时校验原账号与开户计划不能交叉，防止绕过登录名锁。
func (b HireBinding) operation(k HireKey, run func(HireIssuer) error) (roles.AccountOperation, error) {
	account := k.Match.Account
	if account < 0 || account > math.MaxUint32 || (account == 0) != (b.Username != "") || b.Related == nil || b.Issuer == nil {
		return roles.AccountOperation{}, ErrHireDeclined
	}
	op := roles.AccountOperation{Write: true, Related: b.Related, Username: b.Username, TargetID: uint32(account)}
	op.Run = func(ctx context.Context, tx *ent.Tx, v roles.AccountSnapshot) error {
		issuer, err := b.Issuer(ctx, tx, v)
		if err != nil {
			return err
		}
		return run(issuer)
	}
	return op, nil
}

// hireFailure 不将未核清的命令冲突或系统故障标作确定未收。
func hireFailure(err error) error {
	if errors.Is(err, roles.ErrForbidden) || errors.Is(err, roles.ErrInvalid) {
		return errors.Join(ErrHireDeclined, err)
	}
	return err
}
