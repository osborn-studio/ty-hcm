// 重核只收回失效的核对资格或申请，不得代替实际核卡或批准新版本。
package service

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Reassess 原命令在锁内取得权限变化后使用，不能用核对失败替换申请失败。
func (q CardApplication) Reassess(ctx context.Context, tx *ent.Tx) error {
	a, k := q.Command.Adoption, q.Command.Claim
	if a.Field != "CARD" || k.Book != q.Operator.Actor.BookID || k.Binding != q.Operator.Binding || k.Member != int64(q.Operator.Actor.MembershipID) || k.Actor != q.Operator.Person {
		return roles.ErrForbidden
	}
	if err := lockProfileApplication(ctx, tx, q.Operator, a); err != nil {
		return err
	}
	if err := q.Source.Require(ctx, tx, a.Tenant, k); err != nil {
		return err
	}
	result := q.Decision.Next()
	if result != "REASSIGN" && result != "INVALID" {
		return roles.ErrConflict
	}
	if result == "REASSIGN" {
		// 实际工作已变时不能以核对人失权为由搬用旧依据。
		if err := q.Decision.Current.Scope.verifyUses(ctx, tx, a); err != nil {
			return err
		}
	}
	if err := k.CloseReviewPool(ctx, tx, a.Tenant, a.At); err != nil {
		return err
	}
	return q.retire(ctx, tx, result)
}

// retire 纯失权保留原提交证据，关闭旧池后换代挂起，等公共权限层给出合格新来源。
func (q CardApplication) retire(ctx context.Context, tx *ent.Tx, result string) error {
	a, k := q.Command.Adoption, q.Command.Claim
	original := q.Decision.Frozen.Scope.Submitter
	update := tx.HcmPerReview.Update().Where(r.ID(k.ID), r.TenantID(a.Tenant), r.BookID(k.Book), r.RevisionID(*a.Revision), r.Kind("CARD"),
		r.State("PENDING"), r.Version(k.Expected), r.Generation(k.Generation), r.BasisDigest(k.Basis), r.DecidedAtIsNil(),
		r.MemberID(original.Member), r.BindingID(original.Binding), r.ActorKey(original.Actor))
	if result == "REASSIGN" {
		update.AddGeneration(1).SetState("BLOCKED")
	} else {
		update.SetState("INVALID")
	}
	n, err := update.AddVersion(1).SetUpdatedAt(a.At).Save(ctx)
	if err == nil && n != 1 {
		return roles.ErrConflict
	}
	return err
}
