// 组织治理在整合工作台内复用企业会话和 Wire 注入的服务。
package service

import (
	"context"
	"errors"
	kerr "github.com/go-kratos/kratos/v2/errors"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	identity "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/orgmapping"
	"go-wind-admin/app/admin/service/internal/roles"
)

// orgFailure 只呈现业务冲突，不公开审批源与其他账套详情。
func orgFailure(err error) error {
	if errors.Is(err, directory.ErrConflict) || errors.Is(err, roles.ErrConflict) || errors.Is(err, orgmapping.ErrConflict) {
		return kerr.Conflict("ORG_CHANGED", "请核对审批、组织关系、有效期和账套映射，刷新后重新预览")
	}
	return editorError(err)
}

// ReadTree 按企业当地日还原原始组织。
func (s *Platform) ReadTree(ctx context.Context, in *api.OrgDay) (*api.OrgTree, error) {
	u, err := s.userEditor(ctx)
	if err != nil {
		return nil, err
	}
	out, err := u.Tree(ctx, in.GetDay())
	return out, orgFailure(err)
}

// PreviewOrg 试算变更及其对账套的影响。
func (s *Platform) PreviewOrg(ctx context.Context, in *api.OrgApplication) (*api.OrgReview, error) {
	u, err := s.userEditor(ctx)
	if err != nil {
		return nil, err
	}
	out, _, err := u.ChangeOrg(ctx, in, false)
	return out, orgFailure(err)
}

// ApplyOrg 受理同一申请，返回 Holo 的稳定组织编号。
func (s *Platform) ApplyOrg(ctx context.Context, in *api.OrgApplication) (*identity.DirectoryReceipt, error) {
	u, err := s.userEditor(ctx)
	if err != nil {
		return nil, err
	}
	_, out, err := u.ChangeOrg(ctx, in, true)
	return out, orgFailure(err)
}

// ReadVisibleTree 只返回当前获权的目录投影，不经过原组织写入和审批读取路径。
func (s *Platform) ReadVisibleTree(ctx context.Context, in *api.OrgDay) (*api.VisibleOrgTree, error) {
	if !s.BooksEnabled() {
		return nil, dirFailure(directory.ErrForbidden)
	}
	out, err := s.directory.VisibleTree(ctx, token(ctx), in.GetDay())
	if err != nil {
		return nil, dirFailure(err)
	}
	return out, nil
}

// PreviewIntent 在原组织管理授权内核对业务申请和真实可走路径。
func (s *Platform) PreviewIntent(ctx context.Context, in *api.OrgIntent) (*api.OrgDecision, error) {
	u, err := s.userEditor(ctx)
	if err != nil {
		return nil, err
	}
	decision, _, err := u.Intent(ctx, in, false)
	return decision, orgFailure(err)
}

// ApplyIntent 仅重验政策直存，不能将待审批申请作为已核准事项发布。
func (s *Platform) ApplyIntent(ctx context.Context, in *api.OrgIntent) (*identity.DirectoryReceipt, error) {
	u, err := s.userEditor(ctx)
	if err != nil {
		return nil, err
	}
	_, r, err := u.Intent(ctx, in, true)
	return r, orgFailure(err)
}
