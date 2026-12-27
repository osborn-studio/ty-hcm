// 核卡决定仅在原申请、真实候选、复核凭据和全部用途同版时执行。
package service

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/roles"
)

// CardApplication 在原命令事务持有同一份已核授权、核看结论和密封版本。
type CardApplication struct {
	Operator data.EntryOperator // 核对人当前会话
	Source   data.ReviewSource  // 当次有效候选
	Decision CardCheck          // 来自受控核实的本次依据
	Command  data.CardCommand   // 本次原单和密封版本
}

// Confirm 先锁平台账号和原单，任何失败要求外层回滚整笔命令。
func (q CardApplication) Confirm(ctx context.Context, tx *ent.Tx) error {
	a, k := q.Command.Adoption, q.Command.Claim
	if a.Field != "CARD" || k.Book != q.Operator.Actor.BookID {
		return roles.ErrForbidden
	}
	if err := lockProfileApplication(ctx, tx, q.Operator, a); err != nil {
		return err
	}
	if err := q.permitted(ctx, tx); err != nil {
		return err
	}
	if err := q.Decision.Current.Scope.verifyUses(ctx, tx, a); err != nil {
		return err
	}
	q.Command.Claim.Source = q.Source.Key
	if err := data.ConfirmCard(ctx, tx, q.Command); err != nil {
		return err
	}
	return k.CloseReviewPool(ctx, tx, a.Tenant, a.At)
}

// permitted 先复核登录人与来源，原提交人与代理身份也须对应待核行。
func (q CardApplication) permitted(ctx context.Context, tx *ent.Tx) error {
	a, k, g := q.Command.Adoption, q.Command.Claim, q.Decision.Checker
	if !sameOperator(q.Operator, g) || g.Binding != k.Binding || g.Actor != k.Actor || g.Principal != k.Principal || g.Member != k.Member {
		return roles.ErrForbidden
	}
	if err := q.Source.Require(ctx, tx, a.Tenant, k); err != nil {
		return err
	}
	current := q.Decision.Current.Scope
	if q.Source.Key != g.Authority || current.Book != k.Book || q.Decision.Next() != "APPLY" {
		return roles.ErrConflict
	}
	maker := current.Submitter
	principal := r.PrincipalKeyIsNil()
	if maker.Principal != "" {
		principal = r.PrincipalKey(maker.Principal)
	}
	ok, err := tx.HcmPerReview.Query().Where(r.ID(k.ID), r.TenantID(a.Tenant), r.BookID(k.Book), r.RevisionID(*a.Revision), r.Kind("CARD"),
		r.MemberID(maker.Member), r.BindingID(maker.Binding), r.ActorKey(maker.Actor), principal).Exist(ctx)
	if err == nil && !ok {
		return roles.ErrConflict
	}
	return err
}
