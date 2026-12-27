// 已批准委托由内部平台事务接收，不新增用户可写的 HTTP 入口。
package allocation

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ReceiveDelegation 使用原账套管理员身份，同时锁定批准的委托双方。
func (s *Store) ReceiveDelegation(ctx context.Context, a roles.Actor, f DelegationFact) (int64, error) {
	if !f.complete() {
		return 0, roles.ErrInvalid
	}
	op := roles.AccountOperation{Write: true, TargetID: f.Delegate.User}
	op.Related = func(context.Context, *ent.Tx) ([]uint32, error) { return []uint32{f.Principal.User}, nil }
	var id int64
	// 两方账号锁定后才能按原批准件认领命令。
	err := s.within(ctx, a, op, func(x *operation) error {
		q := sourceCommand{x, "DELEGATION_RECORD", "delegate:" + f.Source, f.Key, sourceHash(f)}
		var err error
		id, err = q.saveDelegation(f)
		return err
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

// complete 委托批准和受托人的工作依据各自核对，批准文号不能自动成为独立管理依据。
func (f DelegationFact) complete() bool {
	if f.Principal.User == 0 || f.Delegate.User == 0 || f.Principal.User == f.Delegate.User || f.Principal.Binding == f.Delegate.Binding {
		return false
	}
	if f.Prior < 0 || f.Version < 0 || (f.Prior == 0) != (f.Version == 0) || f.Withdraw && f.Prior == 0 {
		return false
	}
	for _, v := range []string{f.Source, f.Edition, f.Approval, f.Business, f.Node} {
		if strings.TrimSpace(v) == "" || len(v) > 64 {
			return false
		}
	}
	return f.From.Before(f.Until) && !f.From.IsZero() && len(f.Scope) > 0
}

// saveDelegation 授权、原件换版、受理命令及来源任一步失败都撤销整笔。
func (q sourceCommand) saveDelegation(f DelegationFact) (int64, error) {
	old, err := q.prior()
	if err != nil {
		return 0, err
	}
	// 同一请求已受理时直接复用原命令结果。
	if old != nil {
		return strconv.ParseInt(old.ResultRef, 10, 64)
	}
	// 换版只结束指明的旧件，未通过的旧件不得进入新授权。
	if err = q.replaceDelegation(f); err != nil {
		return 0, err
	}
	// 收回不产生新原件，只结束原授权并留下受理命令。
	if f.Withdraw {
		_, err = q.accept(strconv.FormatInt(f.Prior, 10))
		return f.Prior, err
	}
	return q.registerDelegation(f)
}

// registerDelegation 将新授权、受理命令和受托方来源关联到同一版本。
func (q sourceCommand) registerDelegation(f DelegationFact) (int64, error) {
	row, err := q.createDelegation(f)
	if err != nil {
		return 0, err
	}
	cmd, err := q.accept(strconv.FormatInt(row.ID, 10))
	if err != nil {
		return 0, err
	}
	g := grantbasis.Grant{Kind: grantbasis.Delegation, Tenant: row.TenantID, Book: row.BookID, Row: row.ID, Command: cmd.ID,
		Binding: row.DelegateBindingID, Person: q.target.PersonKey, At: q.now, From: row.ValidFrom.Format(time.RFC3339Nano)}
	return row.ID, grantbasis.Approved(q.ctx, q.tx, g, f.Evidence)
}

// replaceDelegation 只能结束指明的同一来源旧件，提前撤销不能把既有截止延后。
func (x *operation) replaceDelegation(f DelegationFact) error {
	tenant, book := int64(x.actor.TenantID), x.actor.BookID
	all := x.tx.HcmDelegation.Query().Where(d.TenantID(tenant), d.BookID(book), d.SourceKey(f.Source))
	if f.Prior == 0 {
		return x.checkUnusedDelegation(all)
	}
	// 委托人的原绑定不能由另一账号替换。
	prior, err := all.Where(d.ID(f.Prior), d.Version(f.Version), d.PrincipalBindingID(f.Principal.Binding),
		d.ValidUntilGT(x.now), d.Or(d.RevokedAtIsNil(), d.RevokedAtGT(x.now))).Only(x.ctx)
	if err != nil {
		return roles.ErrConflict
	}
	if f.Withdraw && (prior.DelegateBindingID != f.Delegate.Binding || prior.SourceVersion != f.Edition) {
		return roles.ErrConflict
	}
	return x.closeDelegation(prior, f)
}

// checkUnusedDelegation 预约仍占用同一批准来源，不能按首次受理重复创建。
func (x *operation) checkUnusedDelegation(all *ent.HcmDelegationQuery) error {
	used, err := all.Where(d.ValidUntilGT(x.now), d.Or(d.RevokedAtIsNil(), d.RevokedAtGT(x.now))).Exist(x.ctx)
	if err != nil {
		return err
	}
	if used {
		return roles.ErrConflict
	}
	return nil
}

// closeDelegation 预约换版在新件生效时衔接，直接撤回允许指定不晚于原授权的收回时刻。
func (x *operation) closeDelegation(prior *ent.HcmDelegation, f DelegationFact) error {
	at := x.now
	if !f.Withdraw && f.From.After(at) {
		at = f.From
	}
	if f.Withdraw && !f.WithdrawAt.IsZero() {
		at = f.WithdrawAt
	}
	// 已安排的截止只允许提前，且不得追溯到受理之前。
	if at.Before(x.now) || prior.RevokedAt != nil && !at.Before(*prior.RevokedAt) {
		return roles.ErrConflict
	}
	if at.After(prior.ValidUntil) {
		at = prior.ValidUntil
	}
	err := x.tx.HcmDelegation.UpdateOne(prior).Where(d.Version(f.Version)).SetRevokedAt(at).AddVersion(1).Exec(x.ctx)
	if err != nil {
		return err
	}
	return (grantbasis.Ending{Tenant: prior.TenantID, Kind: grantbasis.Delegation, Rows: []int64{prior.ID}, At: at}).Close(x.ctx, x.tx)
}

// createDelegation 以受控人员记录重新定位主成员，再核实双方的有效业务范围。
func (x *operation) createDelegation(f DelegationFact) (*ent.HcmDelegation, error) {
	if !x.now.Before(f.Until) {
		return nil, roles.ErrConflict
	}
	return x.bindDelegation(f)
}

// bindDelegation 校验批准时的双方绑定，保留受托方作为登记目标。
func (x *operation) bindDelegation(f DelegationFact) (*ent.HcmDelegation, error) {
	// 委托人的账号必须仍是批准时的主成员。
	if err := x.targetAccount(f.Principal.User); err != nil {
		return nil, err
	}
	principal := x.target
	// 受托人的账号同样重新定位，不能沿用申请时的旧绑定。
	if err := x.targetAccount(f.Delegate.User); err != nil {
		return nil, err
	}
	// 任一方在受理前换过主绑定即视为另一件授权。
	if principal.BindingID != f.Principal.Binding || x.target.BindingID != f.Delegate.Binding {
		return nil, roles.ErrForbidden
	}
	raw, err := json.Marshal(f.Scope)
	if err != nil {
		return nil, err
	}
	return x.insertDelegation(f, int64(principal.MembershipID), raw)
}

// insertDelegation 只写新原件。从未使用过的来源版本才能进入后续登记。
func (x *operation) insertDelegation(f DelegationFact, member int64, raw []byte) (*ent.HcmDelegation, error) {
	row, err := x.tx.HcmDelegation.Create().SetTenantID(int64(x.actor.TenantID)).SetBookID(x.actor.BookID).
		SetPrincipalMemberID(member).SetPrincipalBindingID(f.Principal.Binding).
		SetDelegateMemberID(int64(x.target.MembershipID)).SetDelegateBindingID(x.target.BindingID).
		SetBusinessCode(f.Business).SetNodeCode(f.Node).SetScopeSpec(raw).SetSourceKey(f.Source).
		SetSourceVersion(f.Edition).SetApprovedRef(f.Approval).SetValidFrom(f.From).SetValidUntil(f.Until).Save(x.ctx)
	if ent.IsConstraintError(err) {
		return nil, roles.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	return row, x.verifyDelegation(row)
}
