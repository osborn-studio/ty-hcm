// 只缩短原授权来源的时段，撤销与重授不会改写历史凭据。
package grantbasis

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperaccesslink"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"time"
)

// Ending 仅包含上层已在原账套核对过的原件。
type Ending struct {
	Tenant int64     // 授权企业
	Kind   string    // 确定原表，三种编号不能混用
	Rows   []int64   // 本次已撤销的授权行
	At     time.Time // 撤销实际生效时间
}

// Close 使用同一数据库事务，批量结束对应授权的有效链接和依据。
func (e Ending) Close(ctx context.Context, tx *ent.Tx) error {
	if len(e.Rows) == 0 {
		return nil
	}
	ids, err := tx.HcmPerAccessLink.Query().Where(l.TenantID(e.Tenant), l.Kind(e.Kind), l.GrantRowIDIn(e.Rows...)).IDs(ctx)
	if err != nil {
		return err
	}
	if err = e.closeBasis(ctx, tx, ids); err != nil || len(ids) == 0 {
		return err
	}
	// 数据库只准结束一次，预约提前收回由原表和依据共同收紧。
	return tx.HcmPerAccessLink.Update().Where(l.IDIn(ids...), l.EndedAtIsNil()).
		SetEndedAt(e.At).SetUpdatedAt(e.At).AddVersion(1).Exec(ctx)
}

// CloseBasis 只收紧授权依据结束时刻，不改写已有未来结束时刻的链接。
func (e Ending) CloseBasis(ctx context.Context, tx *ent.Tx) error {
	if len(e.Rows) == 0 {
		return nil
	}
	ids, err := tx.HcmPerAccessLink.Query().Where(l.TenantID(e.Tenant), l.Kind(e.Kind), l.GrantRowIDIn(e.Rows...)).IDs(ctx)
	if err != nil {
		return err
	}
	return e.closeBasis(ctx, tx, ids)
}

// closeBasis 同号异表通过来源类别或精确的链接主键区分，不能延后原截止。
func (e Ending) closeBasis(ctx context.Context, tx *ent.Tx, ids []int64) error {
	return tx.HcmPerGrantBasis.Update().Where(b.TenantID(e.Tenant), b.GrantRowIDIn(e.Rows...),
		b.Or(b.AccessLinkIDIn(ids...), b.And(b.AccessLinkIDIsNil(), b.SourceKey(e.Kind))),
		b.Or(b.EndAtIsNil(), b.EndAtGT(e.At))).SetEndAt(e.At).SetUpdatedAt(e.At).AddVersion(1).Exec(ctx)
}
