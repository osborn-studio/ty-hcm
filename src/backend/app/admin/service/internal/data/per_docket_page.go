// 本人操作、异动和离职确认共用原单、关联账号及业务版本的事务前置核对。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DocketPage 只接受最初展示的业务版本，不含请求方自报的企业、权限或人员键。
type DocketPage struct {
	Case       int64 // 受理原单
	Revision   int64 // 当前修订
	Version    int64 // 办理版本
	OwnerEpoch int64 // 经办代
	FillEpoch  int64 // 填写代
}

// Lock 仅作为未进入审批的独立办理事务第一步。经办授权和本人身份仍须在锁内核对。
func (q DocketPage) Lock(ctx context.Context, tx *ent.Tx, a roles.Actor) (*ent.HcmPerDocket, error) {
	if tx == nil || a.MembershipID == 0 || a.BookID <= 0 || q.Case <= 0 {
		return nil, roles.ErrNotFound
	}
	scope := PERApprovalScope{Tenant: int64(a.TenantID), Book: a.BookID, Case: q.Case}
	if _, err := roles.LockPersonnel(ctx, tx, a, roles.AccountOperation{Related: scope.checkedAccounts()}); err != nil {
		return nil, err
	}
	// 取齐关联账号后才锁定原单和当前修订，键变化须重启整个事务。
	ok, err := scope.Lock(ctx, tx)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, roles.ErrWorkSetChanged
	}
	return q.current(ctx, tx, a)
}

// checkedAccounts 只复用公共审批查键，锁前和锁后任一业务集合变化均须整笔重取。
func (s *PERApprovalScope) checkedAccounts() func(context.Context, *ent.Tx) ([]uint32, error) {
	var checked bool
	return func(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
		before := *s
		ids, err := s.Related(ctx, tx)
		if err == nil && checked && !s.SameKeys(before) {
			return nil, roles.ErrWorkSetChanged
		}
		checked = true
		return ids, err
	}
}

// current 未进入同企业原账套不暴露存在性，旧页面不得自动跟到新代。
func (q DocketPage) current(ctx context.Context, tx *ent.Tx, a roles.Actor) (*ent.HcmPerDocket, error) {
	row, err := tx.HcmPerDocket.Query().Where(d.TenantID(int64(a.TenantID)), d.BookID(a.BookID), d.CaseID(q.Case)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, roles.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if row.RevisionID != q.Revision || row.Version != q.Version || row.OwnerEpoch != q.OwnerEpoch || row.FillEpoch != q.FillEpoch {
		return nil, roles.ErrConflict
	}
	return row, nil
}
