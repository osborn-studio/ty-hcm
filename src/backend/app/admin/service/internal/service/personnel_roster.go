// 按当前登录和选账读取人员名册，备注只接受明确的字段掩码。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// rosterCall 限流并校验请求体，任何失败都不能返回残留字段。
func rosterCall[T any](ctx context.Context, s *Platform, in proto.Message, run func(directory.SelfAccess) (*T, error)) (out *T, err error) {
	defer protectDraft(&out, &err)
	if !takePersonnelSlot(personnelSlots) {
		return nil, personnelFailure(errPERBusy)
	}
	defer func() { <-personnelSlots }()
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, personnelFailure(err)
	}
	// 严格匹配所有嵌套字段。
	if !draftBody(ctx, in) {
		return nil, personnelFailure(roles.ErrInvalid)
	}
	out, err = run(directory.SelfAccess{Store: s.roles, User: a, Files: s.directory})
	if err != nil {
		return nil, approvalError(err)
	}
	return out, nil
}

// PersonnelRoster 读取一页及当前筛选的统计。
func (s *Platform) PersonnelRoster(ctx context.Context, in *api.PersonnelRosterQuery) (*api.PersonnelRosterReply, error) {
	return rosterCall(ctx, s, in, func(a directory.SelfAccess) (*api.PersonnelRosterReply, error) {
		return a.Roster(s.rosterMaterials(ctx, a), in, nil)
	})
}

// PersonnelDetail 重新核对当前可见关系。
func (s *Platform) PersonnelDetail(ctx context.Context, in *api.PersonnelRosterTarget) (*api.PersonnelRosterReply, error) {
	return rosterCall(ctx, s, in, func(a directory.SelfAccess) (*api.PersonnelRosterReply, error) {
		return a.Roster(s.rosterMaterials(ctx, a), in.GetQuery(), in)
	})
}

// SavePersonnelNote 仅提交独立的人员备注补丁。
func (s *Platform) SavePersonnelNote(ctx context.Context, in *api.PersonnelNoteRequest) (*api.PersonnelRosterItem, error) {
	return rosterCall(ctx, s, in, func(a directory.SelfAccess) (*api.PersonnelRosterItem, error) {
		return a.RosterNote(s.rosterMaterials(ctx, a), in)
	})
}

// rosterMaterials 资料仓储只按已登录的企业装配，缺密钥时不启用旧人员表写入。
func (s *Platform) rosterMaterials(ctx context.Context, a directory.SelfAccess) context.Context {
	if s.Materials == nil {
		return ctx
	}
	return directory.WithRosterNotes(ctx, s.Materials(int64(a.User.TenantID)))
}
