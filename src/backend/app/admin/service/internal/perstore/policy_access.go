// 主库回读只复核原操作资格，不重复决定，也不沿用首次办理时的授权。
package perstore

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CheckDraft 检查准备命令的声明范围。原请求号是否对应此份原文另由受理摘要确认。
func (s PolicySession) CheckDraft(ctx context.Context, tx *ent.Tx, d PolicyDraft) error {
	from, err := time.Parse(time.DateOnly, d.From)
	if err != nil {
		return roles.ErrInvalid
	}
	x := policyDesk{PolicySession: s, ctx: ctx, tx: tx, key: policyScope{s.Tenant, d.Kind, d.Key}}
	if tx == nil || !x.key.valid() {
		return roles.ErrInvalid
	}
	// 能力预检不能替代当前绑定复核。
	if err = s.currentBinding(ctx, tx); err != nil {
		return err
	}
	_, err = x.checkedPolicy(per.ConfigLoad, d.Spec, from)
	return err
}

// CheckDecision 使用原号和冻结修订查准备人。允许回读已经核对的本账号命令，不能代替决定时的待核状态检查。
func (s PolicySession) CheckDecision(ctx context.Context, tx *ent.Tx, d PolicyDecision) error {
	if tx == nil {
		return roles.ErrInvalid
	}
	if err := s.currentBinding(ctx, tx); err != nil {
		return err
	}
	// 回查路径只读原件，首次决定仍须重新按固定顺序锁同键全版。
	v, err := tx.HcmPerPolicy.Query().Where(p.TenantID(s.Tenant), p.ID(d.ID), p.Kind(d.Kind), p.PolicyKey(d.Key),
		p.RevisionNo(d.Revision), p.Digest(d.Digest), p.MakerBindingIDNotNil()).Only(ctx)
	if err != nil {
		return err
	}
	if v.CheckerBindingID != nil && *v.CheckerBindingID != s.Binding {
		return roles.ErrForbidden
	}
	x := policyDesk{PolicySession: s, ctx: ctx, tx: tx, key: policyScope{s.Tenant, d.Kind, d.Key}, next: v}
	_, err = x.checkedPolicy(per.ConfigConfirm, x.next.Spec, x.next.ValidFrom)
	return err
}
