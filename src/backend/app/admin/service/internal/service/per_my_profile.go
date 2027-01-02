// 本人资料接口：只按当前登录会话读取，逐项写出约定字段。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
)

// profileServed 标记接口已随本次构建发布，「我的资料」菜单由此打开。
func (s *Platform) profileServed() {}

// ReadMyProfile 请求带任何参数或正文都拒绝，避免调用方以为可以指定他人。
func (s *Platform) ReadMyProfile(ctx context.Context, _ *api.Empty) (*api.MyProfileReply, error) {
	return draftResult(personnelAction(ctx, func(ctx context.Context) (*api.MyProfileReply, error) {
		if !emptyPersonnelRequest(ctx) {
			return nil, roles.ErrInvalid
		}
		row, err := directory.ReadMyProfile(ctx, s.auth, token(ctx))
		if err != nil {
			return nil, err
		}
		return projectMyProfile(row), nil
	}))
}

// projectMyProfile 逐项写出白名单字段，读取结果新增字段时不会自动外露。
func projectMyProfile(row directory.MyProfile) *api.MyProfileReply {
	out := &api.MyProfileReply{Linked: row.Linked, Name: row.Name}
	for _, job := range row.Jobs {
		out.Jobs = append(out.Jobs, &api.MyProfileJob{
			Company: job.Company, StaffNo: job.StaffNo, Department: job.Department,
			Store: job.Store, Position: job.Position, Supervisor: job.Supervisor,
			Relation: job.Relation, Status: job.Status, HiredOn: job.HiredOn,
		})
	}
	return out
}
