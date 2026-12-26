// 只读查重，所有身份均从登录会话获取。
package service

import (
	"context"
	"encoding/json"
	"io"

	// 复用平台 HTTP 请求取证及会话授权。
	khttp "github.com/go-kratos/kratos/v2/transport/http"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// MatchPersonnel 在获得独立查重授权之前不解析来源。
func (s *Platform) MatchPersonnel(ctx context.Context, in *api.PersonnelMatchRequest) (*api.PersonnelMatchReply, error) {
	return s.matchSource(ctx, in, false)
}

// PendingPersonnel 按独立待核权限回查当前状态。
func (s *Platform) PendingPersonnel(ctx context.Context, in *api.PersonnelMatchRequest) (*api.PersonnelMatchReply, error) {
	return s.matchSource(ctx, in, true)
}

// matchSource 拒绝跨入口复用输入，使用相同的会话和资源上限。
func (s *Platform) matchSource(ctx context.Context, in *api.PersonnelMatchRequest, pending bool) (*api.PersonnelMatchReply, error) {
	if !takePersonnelSlot(personnelSlots) {
		return nil, personnelFailure(errPERBusy)
	}
	defer func() { <-personnelSlots }()
	// 先确认有效会话，拒绝通过查询串覆盖正文对象。
	a, err := s.auth.Resolve(ctx, token(ctx))
	if err != nil {
		return nil, personnelFailure(err)
	}
	if !validMatchRequest(ctx, in, pending) {
		return nil, personnelFailure(roles.ErrInvalid)
	}
	// 查重在当前选账事务内完成，异常只发布错误分类。
	access := directory.SelfAccess{Store: s.roles, User: a}
	if s.legacyDisabled {
		return nil, disabledAfter(access.LegacyMatchAccess(ctx, in))
	}
	out, err := access.MatchPersonnel(ctx, in)
	if err != nil {
		return nil, personnelFailure(err)
	}
	return out, nil
}

// validMatchRequest 对照 Kratos 保留的原始正文，避免未知字段被忽略或由查询串覆盖。
func validMatchRequest(ctx context.Context, in *api.PersonnelMatchRequest, pending bool) bool {
	req, ok := khttp.RequestFromServerContext(ctx)
	if !ok || req.URL.RawQuery != "" || req.Body == nil || pending != (in.GetTraceId() != "") {
		return false
	}
	// 只允许三个引用字段及待核回查的跟踪号。
	raw, err := io.ReadAll(io.LimitReader(req.Body, 4097))
	var body map[string]string
	if err != nil || len(raw) > 4096 || !scopecatalog.ValidDocument(raw) || json.Unmarshal(raw, &body) != nil {
		return false
	}
	trace, present := body["traceId"]
	delete(body, "traceId")
	return present == pending && trace == in.TraceId && len(body) == 3 && body["sourceKey"] == in.SourceKey &&
		body["objectId"] == in.ObjectId && body["sourceVersion"] == in.SourceVersion
}
