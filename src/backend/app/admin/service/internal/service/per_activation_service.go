// 激活由平台当面核验和交付，禁止通过发单或 HR 代录取密。
package service

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ActivationClaim 平台在当前锁内要重核的本人、目的和单次凭据。
type ActivationClaim struct {
	Verb      string                // ISSUE 或 CONSUME
	Ticket    data.ActivationTicket // 本人持有的单次凭据
	Operator  uint32                // 当前平台操作人
	CommandID int64                 // 本次命令，锁内预查后写入
}

// ActivationVerifier 平台在当前命令和身份锁内核本人、操作人、期限及本次目的。
type ActivationVerifier interface {
	// VerifyActivation 只返回平台核准的身份，不能从页面直接接受主体。
	VerifyActivation(context.Context, *ent.Tx, ActivationClaim) (data.Activation, error)
}

// ActivationService 调用方负责同事务保存命令结果并在提交后向本人交付一次。
type ActivationService struct {
	Actor    roles.Actor        // 平台本次核定的操作人
	Target   uint32             // 平台预查的待激活账号
	Platform ActivationVerifier // 用户管理实名核实
	Identity *identity.Manager  // 平台口令策略
}

// ActivationInput 本人通过原密码协议提交的单次票据及口令密文。
type ActivationInput struct {
	Ticket  data.ActivationTicket // 激活票据
	Encoded string                // 传输密文
}

// personnelAction 复用人事白名单日志，不记录业务入参、正文或凭据。
func personnelAction[T any](ctx context.Context, run func(context.Context) (T, error)) (T, error) {
	var zero T
	ctx, err := startPersonnelAction(ctx)
	if err != nil {
		return zero, err
	}
	out, err := run(ctx)
	// 结果记录失败不返回敏感内容，调用方回滚。
	if logErr := perlog.Record(ctx, dependencyResult(err), err); logErr != nil {
		return zero, logErr
	}
	if err != nil {
		return zero, err
	}
	return out, nil
}

// startPersonnelAction 已有入口保留同一追踪号。
func startPersonnelAction(ctx context.Context) (context.Context, error) {
	if perlog.Trace(ctx) == "" {
		return perlog.Begin(ctx, "PERSONNEL")
	}
	return ctx, perlog.Record(ctx, "START", nil)
}

// Lock 先按操作人与目标账号取统一人事锁，命令预查必须在这之后重做。
func (s ActivationService) Lock(ctx context.Context, tx *ent.Tx) error {
	if tx == nil || s.Platform == nil || s.Target == 0 || s.Actor.UserID == 0 || s.Actor.TenantID == 0 {
		return roles.ErrForbidden
	}
	_, err := roles.LockPersonnel(ctx, tx, s.Actor, roles.AccountOperation{TargetID: s.Target})
	return err
}

// VerifyLocked 只在已持锁事务内核平台结论，不接受页面或调用方直接给出的主体。
func (s ActivationService) VerifyLocked(ctx context.Context, tx *ent.Tx, claim ActivationClaim) (data.Activation, error) {
	a, err := s.Platform.VerifyActivation(ctx, tx, claim)
	if err != nil {
		return data.Activation{}, err
	}
	// 当面核实发现其他账号必须整笔退出，不能转用未锁定的身份。
	if a.Tenant != s.Actor.TenantID || a.Operator != s.Actor.UserID || a.User != s.Target {
		return data.Activation{}, roles.ErrForbidden
	}
	return a, nil
}

// verify 无平台核实或缺失命令事务时拒绝。
func (s ActivationService) verify(ctx context.Context, tx *ent.Tx, verb string) (data.Activation, error) {
	if err := s.Lock(ctx, tx); err != nil {
		return data.Activation{}, err
	}
	return s.VerifyLocked(ctx, tx, ActivationClaim{Verb: verb, Operator: s.Actor.UserID})
}

// Issue 经平台面对面核实后才能发行或重发。
func (s ActivationService) Issue(ctx context.Context, tx *ent.Tx) (data.ActivationTicket, error) {
	return personnelAction(ctx, func(ctx context.Context) (data.ActivationTicket, error) {
		a, err := s.verify(ctx, tx, "ISSUE")
		if err != nil {
			return data.ActivationTicket{}, err
		}
		return data.IssueActivation(ctx, tx, a)
	})
}

// Consume 复用平台设密策略，不重新实现口令传输。
func (s ActivationService) Consume(ctx context.Context, tx *ent.Tx, in ActivationInput) error {
	_, err := personnelAction(ctx, func(ctx context.Context) (bool, error) {
		a, err := s.verify(ctx, tx, "CONSUME")
		if err != nil {
			return false, err
		}
		return true, s.ConsumeLocked(ctx, tx, a, in)
	})
	return err
}

// ConsumeLocked 在已核身份上按原密码协议设密，只允许本次受核人自行办理。
func (s ActivationService) ConsumeLocked(ctx context.Context, tx *ent.Tx, a data.Activation, in ActivationInput) error {
	if a.User != a.Operator || s.Identity == nil {
		return roles.ErrForbidden
	}
	hash, err := s.Identity.OnboardPassword(in.Encoded)
	if err != nil {
		return err
	}
	return data.ConsumeActivation(ctx, tx, data.ActivationUse{Verified: a, Ticket: in.Ticket, PasswordHash: hash})
}

// Used 仅允许本人复查消费结果。
func (s ActivationService) Used(ctx context.Context, tx *ent.Tx, number int64) (bool, error) {
	return personnelAction(ctx, func(ctx context.Context) (bool, error) {
		a, err := s.verify(ctx, tx, "RESULT")
		if err != nil {
			return false, err
		}
		return data.ActivationUsed(ctx, tx.Client(), a, number)
	})
}
