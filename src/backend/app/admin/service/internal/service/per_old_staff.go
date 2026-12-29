// 原册专用入口沿用人员选账、受控资料、严格正文校验和安全错误映射。
package service

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	"google.golang.org/protobuf/proto"
)

// oldStaffCall 任一资料依赖缺失都停止，不走普通填号。
func oldStaffCall[T any](ctx context.Context, s *Platform, in proto.Message, run func(directory.OldStaffAccess) (*T, error)) (*T, error) {
	return rosterCall(ctx, s, in, func(a directory.SelfAccess) (*T, error) {
		store, err := (SelfPortImpl{Materials: s.Materials}).store(int64(a.User.TenantID))
		if err != nil {
			return nil, err
		}
		return run(directory.OldStaffAccess{SelfAccess: a, Materials: store})
	})
}

// PrepareOldStaff 发起页登记独立原册核对案。
func (s *Platform) PrepareOldStaff(ctx context.Context, q *api.OldStaffPreparation) (*api.OldStaffReply, error) {
	return oldStaffCall(ctx, s, q, func(a directory.OldStaffAccess) (*api.OldStaffReply, error) {
		file := &api.ProfileMaterialUpload{Size: q.Size, Extension: q.Extension, Digest: q.Digest}
		if !materialFileValid(file, "PROOF") || !entryRequest.MatchString(q.RequestId) {
			return nil, roles.ErrInvalid
		}
		return a.PrepareOldStaff(ctx, q)
	})
}

// UploadOldStaff 最后一块合件成功才移入待核。
func (s *Platform) UploadOldStaff(ctx context.Context, q *api.OldStaffUpload) (*api.OldStaffReply, error) {
	return oldStaffCall(ctx, s, q, func(a directory.OldStaffAccess) (*api.OldStaffReply, error) {
		if _, err := materialPhaseValid(&api.ProfileMaterialUpload{Phase: q.Phase, Content: q.Content, Ordinal: q.Ordinal, PartDigest: q.PartDigest}); err != nil {
			return nil, err
		}
		return a.UploadOldStaff(ctx, q)
	})
}

// ListOldStaff 工作台我的待办的核实原工号列表。
func (s *Platform) ListOldStaff(ctx context.Context, q *api.OldStaffQuery) (*api.OldStaffPage, error) {
	return oldStaffCall(ctx, s, q, func(a directory.OldStaffAccess) (*api.OldStaffPage, error) { return a.ListOldStaff(ctx, q) })
}

// ViewOldStaff 只返回本次获权原件和查阅键。
func (s *Platform) ViewOldStaff(ctx context.Context, q *api.OldStaffView) (*api.OldStaffReply, error) {
	return oldStaffCall(ctx, s, q, func(a directory.OldStaffAccess) (*api.OldStaffReply, error) {
		if q.ReadKey != "" {
			return nil, roles.ErrInvalid
		}
		if q.IssueOnly {
			return a.OriginalIssue(ctx, q)
		}
		v, err := a.OldStaffView(ctx, q)
		if err != nil {
			return nil, err
		}
		// 原件读取成功后才返回本次核看凭据。
		receipt, err := (ViewService{Store: v.Repo}).Receive(viewer.NewSystemViewerContext(ctx), v.Request)
		if err != nil {
			return nil, err
		}
		v.Reply.Content, v.Reply.Extension, v.Reply.ReadKey = receipt.Content, receipt.Extension, receipt.Key
		return v.Reply, nil
	})
}

// ShowOldStaff 传输完成且客户端已展示，才追加展示回执。
func (s *Platform) ShowOldStaff(ctx context.Context, q *api.OldStaffView) (*api.OldStaffReply, error) {
	return oldStaffCall(ctx, s, q, func(a directory.OldStaffAccess) (*api.OldStaffReply, error) {
		if q.ReadKey == "" {
			return nil, roles.ErrInvalid
		}
		v, err := a.OldStaffView(ctx, q)
		if err != nil {
			return nil, err
		}
		err = (ViewService{Store: v.Repo}).Displayed(viewer.NewSystemViewerContext(ctx), per.ViewTicket{Request: v.Request, ReadKey: q.ReadKey})
		return v.Reply, err
	})
}

// DecideOldStaff 原核对案通过或退补均不替代后续入职审批。
func (s *Platform) DecideOldStaff(ctx context.Context, q *api.OldStaffDecision) (*api.OldStaffReply, error) {
	return oldStaffCall(ctx, s, q, func(a directory.OldStaffAccess) (*api.OldStaffReply, error) {
		if !entryRequest.MatchString(q.RequestId) {
			return nil, roles.ErrInvalid
		}
		return a.DecideOldStaff(ctx, q)
	})
}
