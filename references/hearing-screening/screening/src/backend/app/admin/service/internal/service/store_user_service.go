package service

import (
	"context"
	"fmt"
	"strconv"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/emptypb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	auditV1 "go-wind-admin/api/gen/go/audit/service/v1"
	storeV1 "go-wind-admin/api/gen/go/store/service/v1"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/pkg/middleware/auth"
)

// StoreUserService 门店用户管理服务（STO 域，绑定驱动可见性 D-01 前置；PRD ver-store-verification-prd.md §2.5/§8.4）。
// 承载店员-门店 1:1 绑定生命周期；VER/DAT/HOM 经 GetUserActiveStoreId/ListUserIdsByStore 注入只读消费（禁 repo 跨包）。
type StoreUserService struct {
	adminV1.StoreUserServiceHTTPServer

	repo             *data.StoreUserRepo             // 门店用户绑定仓库
	operationLogRepo *data.OperationAuditLogRepo     // 操作审计日志仓库（BR-03）
	log              *log.Helper                     // 命名日志
}

// NewStoreUserService 创建门店用户管理服务
func NewStoreUserService(
	ctx *bootstrap.Context,
	repo *data.StoreUserRepo,
	operationLogRepo *data.OperationAuditLogRepo,
) *StoreUserService {
	return &StoreUserService{
		repo:             repo,
		operationLogRepo: operationLogRepo,
		log:              ctx.NewLoggerHelper("service/store_user"),
	}
}

// List 绑定列表（PRD §8.4；过滤 storeId/userId/status）
func (s *StoreUserService) List(ctx context.Context, req *paginationV1.PagingRequest) (*storeV1.ListStoreUserResponse, error) {
	s.log.Infof("【门店用户管理-绑定列表】请求=%s", protoJson(req))
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 剥离自定义过滤键 storeId/userId/status，其余分页/排序参数透传 go-crud
	filter, cleaned := extractStoreUserListFilter(req)
	return s.repo.List(ctx, cleaned, filter)
}

// Bind 建立绑定（PRD §8.4；事务内 INSERT ACTIVE，该用户已有 ACTIVE 则拒绝）
func (s *StoreUserService) Bind(ctx context.Context, req *storeV1.BindStoreUserRequest) (*emptypb.Empty, error) {
	s.log.Infof("【门店用户管理-建立绑定】请求=%s", protoJson(req))
	if req == nil || req.GetUserId() == 0 || req.GetStoreId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	params := &data.StoreUserBindParams{
		UserId: req.GetUserId(), StoreId: req.GetStoreId(),
		OperatorId: operator.GetUserId(), TenantId: operator.GetTenantId(),
		Remark: req.GetRemark(),
	}
	if err = s.repo.Bind(ctx, params); err != nil {
		return nil, err
	}
	// 审计留痕（BR-03）
	s.writeStoreUserAudit(ctx, buildStoreUserAudit(auditV1.OperationAuditLog_CREATE, req.GetUserId(),
		"", fmt.Sprintf(`{"userId":%d,"storeId":%d}`, req.GetUserId(), req.GetStoreId())))
	return &emptypb.Empty{}, nil
}

// Unbind 解除绑定（PRD §8.4；当前 ACTIVE → INACTIVE，店员恢复"无绑定=全量"视角）
func (s *StoreUserService) Unbind(ctx context.Context, req *storeV1.UnbindStoreUserRequest) (*emptypb.Empty, error) {
	s.log.Infof("【门店用户管理-解除绑定】请求=%s", protoJson(req))
	if req == nil || req.GetUserId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.repo.Unbind(ctx, req.GetUserId(), operator.GetUserId()); err != nil {
		return nil, err
	}
	// 审计留痕（BR-03）
	s.writeStoreUserAudit(ctx, buildStoreUserAudit(auditV1.OperationAuditLog_DELETE, req.GetUserId(),
		fmt.Sprintf(`{"userId":%d}`, req.GetUserId()), ""))
	return &emptypb.Empty{}, nil
}

// Rebind 换绑（PRD §8.4；事务内停旧 ACTIVE + 建新 ACTIVE，保留换店历史）
func (s *StoreUserService) Rebind(ctx context.Context, req *storeV1.RebindStoreUserRequest) (*emptypb.Empty, error) {
	s.log.Infof("【门店用户管理-换绑】请求=%s", protoJson(req))
	if req == nil || req.GetUserId() == 0 || req.GetStoreId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 换绑前查旧门店（审计 before）
	beforeStoreId, _, _ := s.repo.GetUserActiveStoreId(ctx, req.GetUserId())
	params := &data.StoreUserBindParams{
		UserId: req.GetUserId(), StoreId: req.GetStoreId(),
		OperatorId: operator.GetUserId(), TenantId: operator.GetTenantId(),
		Remark: req.GetRemark(),
	}
	if err = s.repo.Rebind(ctx, params); err != nil {
		return nil, err
	}
	// 审计留痕（BR-03）
	s.writeStoreUserAudit(ctx, buildStoreUserAudit(auditV1.OperationAuditLog_UPDATE, req.GetUserId(),
		fmt.Sprintf(`{"userId":%d,"storeId":%d}`, req.GetUserId(), beforeStoreId),
		fmt.Sprintf(`{"userId":%d,"storeId":%d}`, req.GetUserId(), req.GetStoreId())))
	return &emptypb.Empty{}, nil
}

// GetUserActiveStoreId 查用户当前 ACTIVE 绑定门店（暴露给 VER/DAT/HOM service 注入，绑定驱动可见性核心）。
// 返回 (storeId, true) 有绑定→按门店收敛；(0, false) 无绑定→全量（同主办方）。
func (s *StoreUserService) GetUserActiveStoreId(ctx context.Context, userId uint32) (uint32, bool, error) {
	return s.repo.GetUserActiveStoreId(ctx, userId)
}

// ListUserIdsByStore 反查门店下所有 ACTIVE 店员（暴露给 VER 核销记录店员名展示等批量场景）
func (s *StoreUserService) ListUserIdsByStore(ctx context.Context, storeId uint32) ([]uint32, error) {
	return s.repo.ListUserIdsByStore(ctx, storeId)
}

// storeUserAuditEntry 门店用户绑定操作审计条目
type storeUserAuditEntry struct {
	action     auditV1.OperationAuditLog_ActionType // 动作类型
	resourceId uint32                               // 用户ID（绑定操作主体）
	beforeData string                               // 操作前数据（JSON）
	afterData  string                               // 操作后数据（JSON）
}

// buildStoreUserAudit 组装门店用户绑定审计条目
func buildStoreUserAudit(action auditV1.OperationAuditLog_ActionType, resourceId uint32, before, after string) *storeUserAuditEntry {
	return &storeUserAuditEntry{action: action, resourceId: resourceId, beforeData: before, afterData: after}
}

// writeStoreUserAudit 写入操作审计日志（BR-03）；审计写入失败仅记错误日志，不阻断业务主流程（对标 writeStoreAudit）
func (s *StoreUserService) writeStoreUserAudit(ctx context.Context, entry *storeUserAuditEntry) {
	operator, err := auth.FromContext(ctx)
	if err != nil {
		s.log.Errorf("审计取操作人失败: %s", err.Error())
		return
	}
	// 审计前后值归一为合法 JSON
	if entry.beforeData == "" {
		entry.beforeData = "{}"
	}
	if entry.afterData == "" {
		entry.afterData = "{}"
	}
	logData := &auditV1.OperationAuditLog{
		UserId:       trans.Ptr(operator.GetUserId()),
		TenantId:     trans.Ptr(operator.GetTenantId()),
		ResourceType: trans.Ptr("store_user"),
		ResourceId:   trans.Ptr(fmt.Sprintf("%d", entry.resourceId)),
		Action:       trans.Ptr(entry.action),
		BeforeData:   trans.Ptr(entry.beforeData),
		AfterData:    trans.Ptr(entry.afterData),
		Success:      trans.Ptr(true),
	}
	if err = s.operationLogRepo.Create(ctx, &auditV1.CreateOperationAuditLogRequest{Data: logData}); err != nil {
		s.log.Errorf("写入门店用户绑定审计失败: %s", err.Error())
	}
}

// extractStoreUserListFilter 解析并剥离分页 query 中的 storeId/userId/status 过滤键（对标 extractStoreListFilter）
func extractStoreUserListFilter(req *paginationV1.PagingRequest) (*data.StoreUserListFilter, *paginationV1.PagingRequest) {
	filter := &data.StoreUserListFilter{}
	kv := parseQueryMap(req.GetQuery())
	if kv == nil {
		return filter, req
	}
	// 摘出自定义键
	if v, ok := kv["storeId"].(string); ok && v != "" {
		if id, err := strconv.ParseUint(v, 10, 32); err == nil {
			filter.StoreId = uint32(id)
		}
		delete(kv, "storeId")
	}
	if v, ok := kv["userId"].(string); ok && v != "" {
		if id, err := strconv.ParseUint(v, 10, 32); err == nil {
			filter.UserId = uint32(id)
		}
		delete(kv, "userId")
	}
	if v, ok := kv["status"].(string); ok && v != "" {
		filter.Status = v
		delete(kv, "status")
	}
	// 以剥离后的 query 重建分页请求（剩余键回写供 go-crud 透传）
	return filter, rebuildPagingRequest(req, kv)
}
