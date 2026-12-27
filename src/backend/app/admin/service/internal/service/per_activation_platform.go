// 当面激活的平台核实只从锁内账号、权限和已核登记推导，不接受页面结论。
package service

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	event "go-wind-admin/app/admin/service/internal/data/ent/hcmperactivation"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// activationVerifier 绑定本次登录身份和平台预查目标，结论仍须锁内重算。
type activationVerifier struct {
	Actor  identity.Actor // 当前登录身份
	Target uint32         // 平台预查的待激活账号
}

// VerifyActivation 按目的分别核用户管理权限、同企业账号、已核登记和当面发行记录。
func (v activationVerifier) VerifyActivation(ctx context.Context, tx *ent.Tx, claim ActivationClaim) (data.Activation, error) {
	if tx == nil || v.Target == 0 || v.Actor.UserID == 0 || v.Actor.TenantID == 0 {
		return data.Activation{}, roles.ErrForbidden
	}
	// 发行时先核当前企业用户管理写权限，消费时只允许本人。
	if claim.Verb == "ISSUE" {
		return v.issue(ctx, tx, claim)
	}
	if claim.Verb == "CONSUME" {
		return v.consume(ctx, tx, claim)
	}
	return data.Activation{}, roles.ErrForbidden
}

// issue 核用户管理写权限、同企业待激活账号及同一已核主体，期限取锁内数据库时间。
func (v activationVerifier) issue(ctx context.Context, tx *ent.Tx, claim ActivationClaim) (data.Activation, error) {
	if !v.manager(ctx, tx) || v.Actor.UserID == v.Target {
		return data.Activation{}, roles.ErrForbidden
	}
	at, err := roles.CurrentTime(ctx, tx, v.Actor.TenantID)
	if err != nil {
		return data.Activation{}, err
	}
	return data.PendingActivation(ctx, tx, data.ActivationAccount{Tenant: v.Actor.TenantID, User: v.Target,
		Operator: v.Actor.UserID, Command: claim.CommandID, At: at})
}

// consume 只用未消费票据定位本人，并核同企业、当前代次和当面发行记录。
func (v activationVerifier) consume(ctx context.Context, tx *ent.Tx, claim ActivationClaim) (data.Activation, error) {
	// 消费只允许本人持完整票号和单次凭据。
	if claim.Operator != v.Actor.UserID || claim.Ticket.Number <= 0 || claim.Ticket.Token == "" {
		return data.Activation{}, roles.ErrForbidden
	}
	// 票据定位后复核同企业、同账号。
	found, err := data.LocateActivation(ctx, tx.Client(), claim.Ticket.Number, claim.Ticket.Token)
	if err != nil {
		return data.Activation{}, err
	}
	if found.Tenant != v.Actor.TenantID || found.User != v.Target {
		return data.Activation{}, roles.ErrForbidden
	}
	// 必须存在由另一管理员当面发行的同代次记录。
	if err = v.issued(ctx, tx, found, claim.Ticket.Number); err != nil {
		return data.Activation{}, err
	}
	// 到期时刻以锁内数据库时间为基准。
	at, err := roles.CurrentTime(ctx, tx, found.Tenant)
	if err != nil {
		return data.Activation{}, err
	}
	return data.PendingActivation(ctx, tx, data.ActivationAccount{Tenant: found.Tenant, User: found.User,
		Operator: found.User, Command: claim.CommandID, At: at})
}

// manager 复用用户管理读写下限，不新增角色或独立授权。
func (v activationVerifier) manager(ctx context.Context, tx *ent.Tx) bool {
	codes, err := directory.Codes(ctx, tx.Client(), v.Actor)
	return err == nil && directory.Allowed(codes, "user", true)
}

// issued 当前代次必须存在由另一管理员当面核实的发行记录。
func (v activationVerifier) issued(ctx context.Context, tx *ent.Tx, a data.Activation, number int64) error {
	ok, err := tx.HcmPerActivation.Query().Where(event.TenantID(int64(a.Tenant)), event.UserID(int64(a.User)),
		event.IssueNo(number), event.Epoch(a.Epoch), event.Kind("ISSUED"), event.OperatorIDNEQ(int64(a.User))).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return roles.ErrForbidden
	}
	return nil
}
