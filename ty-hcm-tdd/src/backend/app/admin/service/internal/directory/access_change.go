package directory

import (
	"context"
	"errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
)

// directRequest 在单一企业事务内办理一次有理由的独立授权。
type directRequest struct {
	accessAdmin                    // 已核身份和授权上限
	in          *api.DirectChange  // 不接受客户端传入字段权限
	write       bool               // 确认标志
	proof       string             // 有效期内的预览摘要
	impact      *api.DirectImpact  // 变更影响
	receipt     *api.DirectReceipt // 回执
}

// ChangeDirect 预演写入与确认执行统一逻辑，预演事务必定回滚。
func (u UserEditor) ChangeDirect(ctx context.Context, q *api.DirectChange, write bool) (*api.DirectImpact, *api.DirectReceipt, error) {
	if q == nil || !validKey(q.RequestKey) || q.GuardVersion <= 0 || q.Revision == "" {
		return nil, nil, ErrInvalid
	}
	x := directRequest{accessAdmin: accessAdmin{user: u, id: q.UserId}, in: q, write: write}
	err := x.run(ctx, true, x.prepare)
	if !write && errors.Is(err, errDirectTrial) {
		err = u.Access.ReviewDirect(u.Actor, x.proof, false)
	}
	if err != nil {
		return nil, nil, err
	}
	return x.impact, x.receipt, nil
}

// prepare 已受理请求只允许相同操作者在相同对象和有效身份下重放。
func (x *directRequest) prepare(ctx context.Context) error {
	if x.id == x.Actor.UserID || x.target.PersonKey == x.grants.Catalog.ManagerKey(x.Actor.UserID) {
		return ErrForbidden
	}
	if err := x.replayDirect(ctx); err != nil || x.receipt != nil {
		return err
	}
	return x.processDirect(ctx)
}

// processDirect 核对审批版本，再执行与预览相同的变更。
func (x *directRequest) processDirect(ctx context.Context) error {
	if x.Guard != x.in.GuardVersion {
		return roles.ErrConflict
	}
	p, err := x.panel(ctx)
	if err != nil {
		return err
	}
	if p.Revision != x.in.Revision {
		return roles.ErrConflict
	}
	x.impact, x.receipt, err = x.grants.Change(ctx, x.Tx, x.in)
	if err != nil {
		return err
	}
	x.proof = orgDigest("direct", x.in, p.Revision, x.impact)
	if !x.write {
		return errDirectTrial
	}
	return x.confirmDirect(ctx)
}

// confirmDirect 问责信息、授权和企业版本整笔提交。
func (x *directRequest) confirmDirect(ctx context.Context) error {
	if err := x.user.Access.ReviewDirect(x.Actor, x.proof, true); err != nil {
		return err
	}
	if err := x.Tx.HcmTenantGuard.UpdateOneID(int64(x.Actor.TenantID)).AddVersion(1).Exec(ctx); err != nil {
		return err
	}
	return x.recordDirect(ctx)
}
