// 专项核对使用公共任务池原来源，不能凭同代的其他人或另一条授权代办。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ReviewSource 当前资格核定的精确来源和版本，不能从客户端接收权限结论。
type ReviewSource struct {
	Pool    int64  // 原池行
	Version int64  // 预期版本
	Key     string // 当前授权来源
	Basis   string // 当前授权依据摘要
}

// Require 在统一企业锁和原单锁内核实当前唯一池行。
func (s ReviewSource) Require(ctx context.Context, tx *ent.Tx, tenant int64, k ReviewClaim) error {
	if s.Pool <= 0 || s.Version <= 0 || s.Key == "" || !digestOK(s.Basis) || !k.assigned() {
		return roles.ErrConflict
	}
	principal := p.PrincipalKeyIsNil()
	if k.Principal != "" {
		principal = p.PrincipalKey(k.Principal)
	}
	ok, err := tx.HcmPerTaskPool.Query().Where(p.TenantID(tenant), p.BookID(k.Book), p.ID(s.Pool), p.Version(s.Version), p.TaskIDIsNil(),
		p.ReviewID(k.ID), p.Generation(k.Generation), p.ClosedAtIsNil(), p.MemberID(k.Member), p.BindingID(k.Binding),
		p.ActorKey(k.Actor), principal, p.SourceKey(s.Key), p.BasisDigest(s.Basis)).Exist(ctx)
	if err == nil && !ok {
		return roles.ErrConflict
	}
	return err
}

// CloseReviewPool 胜者在同一事务关闭本代所有来源，旧意见与已关闭的来源不重写。
func (k ReviewClaim) CloseReviewPool(ctx context.Context, tx *ent.Tx, tenant int64, at time.Time) error {
	n, err := tx.HcmPerTaskPool.Update().Where(p.TenantID(tenant), p.BookID(k.Book), p.ReviewID(k.ID), p.Generation(k.Generation), p.ClosedAtIsNil()).
		SetClosedAt(at).SetUpdatedAt(at).AddVersion(1).Save(ctx)
	if err == nil && n == 0 {
		return roles.ErrConflict
	}
	return err
}

// MatchesPool 对本事务预载的本人直办池行执行与 Require 相同的定位、版本及来源约束。
func (s ReviewSource) MatchesPool(row *ent.HcmPerTaskPool, tenant int64, k ReviewClaim) bool {
	if s.Pool <= 0 || s.Version <= 0 || s.Key == "" || !digestOK(s.Basis) || !k.assigned() || k.Principal != "" {
		return false
	}
	return row != nil && row.TenantID == tenant && row.ID == s.Pool && row.Version == s.Version && row.SourceKey == s.Key && row.BasisDigest == s.Basis && k.ownsPool(row)
}

// ownsPool 只认当代本人直办，不拿委托、旧池或其他成员的池行代替。
func (k ReviewClaim) ownsPool(row *ent.HcmPerTaskPool) bool {
	return row.BookID == k.Book && row.TaskID == nil &&
		row.ReviewID != nil && *row.ReviewID == k.ID && row.Generation == k.Generation && row.ClosedAt == nil && row.MemberID == k.Member &&
		row.BindingID == k.Binding && row.ActorKey == k.Actor && row.PrincipalKey == nil
}
