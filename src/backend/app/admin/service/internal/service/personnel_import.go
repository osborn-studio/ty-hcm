// 所有文件操作使用严格消息校验和统一错误屏蔽。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
	"log"
)

// importCall 分块传输仍须通过普通请求的 64 KiB 校验。
func importCall[I proto.Message, O any](ctx context.Context, s *Platform, in I, run func(directory.SelfAccess, context.Context, I) (*O, error)) (result *O, failure error) {
	defer protectDraft(&result, &failure)
	log.Printf("【员工与任职-预检文件】操作=%T", in)
	if !takePersonnelSlot(personnelSlots) {
		return nil, personnelFailure(errPERBusy)
	}
	defer func() { <-personnelSlots }()
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, personnelFailure(err)
	}
	// 忽略字段或非规范的分块号不能改变重放语义。
	if !draftBody(ctx, in) {
		return nil, personnelFailure(roles.ErrInvalid)
	}
	out, err := run(directory.SelfAccess{Store: s.roles, User: a}, ctx, in)
	if err == directory.ErrImportLimit {
		err = errPERBusy
	}
	return draftResult(out, err)
}

// PersonnelImportTemplate 使用企业账号选账后的原始文件请求。
func (s *Platform) PersonnelImportTemplate(ctx context.Context, in *api.PersonnelImportTemplateRequest) (*api.PersonnelImportFileReply, error) {
	return importCall(ctx, s, in, directory.SelfAccess.ImportTemplate)
}

// UploadPersonnelImport 使用企业账号选账后的原始文件请求。
func (s *Platform) UploadPersonnelImport(ctx context.Context, in *api.PersonnelImportPartRequest) (*api.PersonnelImportProgressReply, error) {
	return importCall(ctx, s, in, directory.SelfAccess.ImportPart)
}

// PersonnelImportProgress 使用企业账号选账后的原始文件请求。
func (s *Platform) PersonnelImportProgress(ctx context.Context, in *api.PersonnelImportQueryRequest) (*api.PersonnelImportProgressReply, error) {
	return importCall(ctx, s, in, directory.SelfAccess.ImportProgress)
}

// PersonnelImportReport 使用企业账号选账后的原始文件请求。
func (s *Platform) PersonnelImportReport(ctx context.Context, in *api.PersonnelImportQueryRequest) (*api.PersonnelImportFileReply, error) {
	return importCall(ctx, s, in, directory.SelfAccess.ImportReport)
}
