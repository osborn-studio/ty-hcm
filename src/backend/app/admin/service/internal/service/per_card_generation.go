// 重核只收回失效的核对资格或申请，不得代替实际核卡或批准新版本。
package service

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Reassess 原命令在锁内取得权限变化后使用，不能用核对失败替换申请失败。
func (q CardApplication) Reassess(ctx context.Context, tx *ent.Tx) error {
	a := q.Command.Adoption
	v, err := q.assess(ctx, tx)
	if err != nil {
		return err
	}
	result := v.next()
	if result != "REASSIGN" && result != "INVALID" {
		return roles.ErrConflict
	}
	if result == "REASSIGN" {
		// 实际工作已变时不能以核对人失权为由搬用旧依据。
		if err := v.decision.Current.Scope.verifyUses(ctx, tx, a); err != nil {
			return err
		}
	}
	return q.revokeGeneration(ctx, tx, v, result)
}

// revokeGeneration 整代撤权与挂起共用原核对事务，任何失败都回滚旧池。
func (q CardApplication) revokeGeneration(ctx context.Context, tx *ent.Tx, v cardReview, result string) error {
	a, k := q.Command.Adoption, q.Command.Claim
	if err := k.CloseReviewPool(ctx, tx, a.Tenant, a.At); err != nil {
		return err
	}
	// 整代撤权失败时回滚已关闭的池，不能留下可用的旧凭据。
	if err := q.Checks.RevokeCard(ctx, tx, v.key); err != nil {
		return err
	}
	// 受阻保留占用，只有原申请失效才允许重新提交。
	if err := q.retire(ctx, tx, result); err != nil || result != "INVALID" {
		return err
	}
	return data.ReleaseCardDocket(ctx, tx, v.row, a.At)
}

// retire 纯失权保留原提交证据，关闭旧池后换代挂起，等公共权限层给出合格新来源。
func (q CardApplication) retire(ctx context.Context, tx *ent.Tx, result string) error {
	a, k := q.Command.Adoption, q.Command.Claim
	update := tx.HcmPerReview.Update().Where(r.ID(k.ID), r.TenantID(a.Tenant), r.BookID(k.Book), r.RevisionID(*a.Revision), r.Kind("CARD"),
		r.State("PENDING"), r.Version(k.Expected), r.Generation(k.Generation), r.BasisDigest(k.Basis), r.DecidedAtIsNil(),
		r.CheckActorKeyIsNil()).ClearProofID().ClearPhotoState().ClearSourceKey()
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
