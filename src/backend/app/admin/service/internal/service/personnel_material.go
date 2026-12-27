// 原件只走独立消息体入口，普通业务请求限额不随原件放大。
package service

import (
	"context"
	"encoding/base64"
	"io"

	// 与普通草稿使用同一会话和限流机制。
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// UploadPersonnelMaterial 登录后先核原始输入和长度，再独立核验上传权限。
func (s *Platform) UploadPersonnelMaterial(ctx context.Context, in *api.PersonnelUploadRequest) (result *api.PersonnelDraftReply, failure error) {
	defer protectDraft(&result, &failure)
	if !takePersonnelSlot(personnelSlots) {
		return nil, personnelFailure(errPERBusy)
	}
	defer func() { <-personnelSlots }()
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, personnelFailure(err)
	}
	if !validUpload(ctx, in) {
		return nil, personnelFailure(roles.ErrInvalid)
	}
	// 失败时统一返回脱敏错误。
	access := directory.SelfAccess{Store: s.roles, User: a}
	if s.legacyDisabled {
		return nil, disabledAfter(access.LegacyUploadAccess(ctx, in.Target))
	}
	return draftResult(access.AttachEntry(ctx, in))
}

// validUpload 复核真实 JSON 消息，解码上限不包含传输编码开销。
func validUpload(ctx context.Context, in *api.PersonnelUploadRequest) bool {
	r, ok := khttp.RequestFromServerContext(ctx)
	if !ok || r.Body == nil || r.URL.RawQuery != "" || len(in.Content) == 0 || len(in.Content) > per.MaterialLimit {
		return false
	}
	if !validDraftInput(in.Target, "UPLOAD") {
		return false
	}
	// 严格反序列化会拒绝未知、重复及无效字段。
	limit := int64(base64.StdEncoding.EncodedLen(per.MaterialLimit) + 4096)
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	var original api.PersonnelUploadRequest
	return err == nil && int64(len(raw)) <= limit && protojson.Unmarshal(raw, &original) == nil && proto.Equal(&original, in)
}

// DownloadPersonnelMaterial 不接收内部文件路径，材料交付只依据本人获权原单。
func (s *Platform) DownloadPersonnelMaterial(ctx context.Context, in *api.PersonnelDownloadRequest) (result *api.PersonnelMaterialBody, failure error) {
	defer protectDraft(&result, &failure)
	if !takePersonnelSlot(personnelSlots) {
		return nil, personnelFailure(errPERBusy)
	}
	defer func() { <-personnelSlots }()
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, personnelFailure(err)
	}
	if !draftBody(ctx, in) || !validDraftInput(in.Target, "DOWNLOAD") || in.Material == nil {
		return nil, personnelFailure(roles.ErrInvalid)
	}
	// 失败时统一返回脱敏错误。
	return draftResult((directory.SelfAccess{Store: s.roles, User: a}).FetchEntry(ctx, in))
}
