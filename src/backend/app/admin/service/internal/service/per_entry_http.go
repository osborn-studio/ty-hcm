// 本人只读入口直接使用 Wire 注入的同一登录管理器，不接受选账、角色或人员参数。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ListMyEntries 核定绑定和原单归属，授权过滤先于计数和分页。
func (s *Platform) ListMyEntries(ctx context.Context, q *api.MyEntriesQuery) (*api.MyEntriesReply, error) {
	return draftResult(personnelAction(ctx, func(ctx context.Context) (*api.MyEntriesReply, error) {
		if q == nil || q.Page == 0 || q.PageSize == 0 || q.PageSize > 100 || !draftBody(ctx, q) {
			return nil, roles.ErrInvalid
		}
		rows, err := s.auth.EntryList(ctx, token(ctx))
		if err != nil {
			return nil, err
		}
		return myEntriesPage(rows, q), nil
	}))
}

// myEntriesPage 以入口稳定主键排序，页码按六十四位计算以防回绕。
func myEntriesPage(rows []identity.EntryListItem, q *api.MyEntriesQuery) *api.MyEntriesReply {
	total := int64(len(rows))
	from := min(int64(q.Page-1)*int64(q.PageSize), total)
	until := min(from+int64(q.PageSize), total)
	out := &api.MyEntriesReply{Total: total, Items: make([]*api.MyEntryStatus, 0, until-from)}
	for _, r := range rows[from:until] {
		out.Items = append(out.Items, projectEntryStatus(r.Scope))
	}
	return out
}

// ReadMyEntryStatus 方法固定为状态目的，取消后不取详情和附件。
func (s *Platform) ReadMyEntryStatus(ctx context.Context, q *api.MyEntryQuery) (*api.MyEntryStatus, error) {
	return draftResult(personnelAction(ctx, func(ctx context.Context) (*api.MyEntryStatus, error) {
		if q == nil || q.CaseId <= 0 || !draftBody(ctx, q) {
			return nil, roles.ErrInvalid
		}
		k, err := s.auth.EntrySession(ctx, token(ctx), q.CaseId, "STATUS")
		if err != nil {
			return nil, err
		}
		return projectEntryStatus(k), nil
	}))
}

// projectEntryStatus 白名单不含成员、核查说明、工资或任何内部凭据。
func projectEntryStatus(k identity.EntryScope) *api.MyEntryStatus {
	return &api.MyEntryStatus{CaseId: k.Case, AccessState: k.State}
}
