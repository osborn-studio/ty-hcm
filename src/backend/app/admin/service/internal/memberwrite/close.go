// 当前和预约分配及其关联范围的批量关闭。
package memberwrite

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// closeOpen 一次查询目标开放段，再批量关闭关联范围和分配。
func closeOpen(ctx context.Context, tx *ent.Tx, in Input) error {
	ids, err := openTargetIDs(ctx, tx, in)
	// 查询失败时不继续写入。
	if err != nil {
		return err
	}
	return closeIDs(ctx, tx, in, ids)
}

// closeIDs 对已经批量读出的开放分配执行两次集合更新。
func closeIDs(ctx context.Context, tx *ent.Tx, in Input, ids []int64) error {
	// 没有开放段时不产生更新语句。
	if len(ids) == 0 {
		return nil
	}
	// 范围与分配使用相同的开放条件和撤销时刻。
	if err := closeScopes(ctx, tx, in, ids); err != nil {
		return err
	}
	err := tx.HcmAssignment.Update().Where(hcmassignment.IDIn(ids...), hcmassignment.ValidUntilGT(in.At),
		openAssignment(in.At)).SetRevokedAt(in.At).AddVersion(1).Exec(ctx)
	if err != nil {
		return err
	}
	return (grantbasis.Ending{Tenant: in.TenantID, Kind: grantbasis.Assignment, Rows: ids, At: in.At}).Close(ctx, tx)
}

// openTargetIDs 只选同企业、账套、成员和角色的未结束分配。
func openTargetIDs(ctx context.Context, tx *ent.Tx, in Input) ([]int64, error) {
	return tx.HcmAssignment.Query().Where(hcmassignment.TenantID(in.TenantID), hcmassignment.BookID(in.BookID),
		hcmassignment.MembershipID(in.MembershipID), hcmassignment.RoleID(in.RoleID),
		hcmassignment.ValidUntilGT(in.At), openAssignment(in.At)).IDs(ctx)
}

// openAssignment 当前与预约段均未在办理时刻或之前撤销。
func openAssignment(at time.Time) predicate.HcmAssignment {
	return hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(at))
}

// closeScopes 批量关闭目标分配对应的开放成员范围。
func closeScopes(ctx context.Context, tx *ent.Tx, in Input, ids []int64) error {
	return tx.HcmMemberScope.Update().Where(hcmmemberscope.AssignmentIDIn(ids...), hcmmemberscope.ValidUntilGT(in.At),
		hcmmemberscope.Or(hcmmemberscope.RevokedAtIsNil(), hcmmemberscope.RevokedAtGT(in.At))).
		SetRevokedAt(in.At).AddVersion(1).Exec(ctx)
}
