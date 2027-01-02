// 待核授权的查看、核准和放弃，只对当前账套的系统管理员开放。
package service

import (
	"context"
	"errors"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ListGrantHolds 只列当前账套未处理的申请。
func (s *Platform) ListGrantHolds(ctx context.Context, _ *api.Empty) (*api.GrantHoldList, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, scopeError(err)
	}
	rows, err := s.allocations.GrantHolds(ctx, a)
	if err != nil {
		return nil, scopeError(err)
	}
	out := &api.GrantHoldList{}
	// 姓名不在此返回，页面按已有名册显示。
	for _, r := range rows {
		d := r.Detail
		out.Items = append(out.Items, &api.GrantHold{Id: r.ID, Initiator: r.Initiator, CreatedAt: r.At.UTC().Format(time.RFC3339),
			Lone: r.Lone, Kind: d.Kind, UserId: d.User, Scope: d.Scope, Direct: d.Direct, Jobs: holdJobs(r.Jobs)})
	}
	return out, nil
}

// holdJobs 只写雇佣编号和公司名称，其他人事资料不进入返回内容。
func holdJobs(rows []allocation.HoldJob) []*api.GrantHoldJob {
	out := make([]*api.GrantHoldJob, 0, len(rows))
	for _, v := range rows {
		out = append(out, &api.GrantHoldJob{Id: v.ID, Company: v.Company})
	}
	return out
}

// ApproveGrantHold 核准人身份、范围和期限都在锁内重新核对。
func (s *Platform) ApproveGrantHold(ctx context.Context, q *api.GrantHoldDecision) (*api.GrantHoldReceipt, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, scopeError(err)
	}
	in := allocation.HoldDecision{ID: q.GetId(), User: q.GetUserId(),
		Evidence: grantbasis.Evidence{Proof: q.GetProof(), Independent: q.GetIndependent(), Jobs: q.GetJobs()}}
	row, err := s.allocations.ApproveGrantHold(ctx, a, in)
	// 与 GetAllocation 相同。多账套新成员在本账套还没有记录时，改用全企业复验。
	if errors.Is(err, roles.ErrNotFound) && s.BooksEnabled() {
		a.RequireShared = true
		row, err = s.allocations.ApproveGrantHold(ctx, a, in)
	}
	if err != nil {
		return nil, scopeError(err)
	}
	return &api.GrantHoldReceipt{Id: q.GetId(), GrantId: row}, nil
}

// DropGrantHold 放弃后申请不能再核准。
func (s *Platform) DropGrantHold(ctx context.Context, q *api.GrantHoldDrop) (*api.GrantHoldReceipt, error) {
	a, err := s.admin(ctx)
	if err != nil {
		return nil, scopeError(err)
	}
	if err = s.allocations.DropGrantHold(ctx, a, q.GetId()); err != nil {
		return nil, scopeError(err)
	}
	return &api.GrantHoldReceipt{Id: q.GetId()}, nil
}
