package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	auditV1 "go-wind-admin/api/gen/go/audit/service/v1"
	authenticationV1 "go-wind-admin/api/gen/go/authentication/service/v1"
	identityV1 "go-wind-admin/api/gen/go/identity/service/v1"
	storeV1 "go-wind-admin/api/gen/go/store/service/v1"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/middleware/auth"
	"go-wind-admin/pkg/oss"
	"go-wind-admin/pkg/qrcodegen"
)

// StoreService 门店管理服务（STO 模块，需求 docs/prd/modules/sto-store-management-prd.md，设计 docs/modules/sto-db-and-flow.md）
type StoreService struct {
	adminV1.StoreServiceHTTPServer

	repo              *data.StoreRepo              // 门店数据仓库
	userRepo          data.UserRepo                // 用户仓库（二维码弹窗操作人姓名回填）
	operationLogRepo  *data.OperationAuditLogRepo  // 操作审计日志仓库（BR-03）
	minioClient       *oss.MinIOClient             // 对象存储客户端（二维码成品图）
	referenceCheckers []data.StoreReferenceChecker // 删除引用校验器集合（STO-R03）
	log               *log.Helper                  // 命名日志
}

// NewStoreService 创建门店管理服务（构造函数参数按脚手架 Wire 惯例不受 4 参上限约束）
func NewStoreService(
	ctx *bootstrap.Context,
	repo *data.StoreRepo,
	userRepo data.UserRepo,
	operationLogRepo *data.OperationAuditLogRepo,
	minioClient *oss.MinIOClient,
	referenceCheckers []data.StoreReferenceChecker,
) *StoreService {
	return &StoreService{
		repo:              repo,
		userRepo:          userRepo,
		operationLogRepo:  operationLogRepo,
		minioClient:       minioClient,
		referenceCheckers: referenceCheckers,
		log:               ctx.NewLoggerHelper("service/store"),
	}
}

// List 查询门店列表（PRD 接口 1；不含验证码类字段）
func (s *StoreService) List(ctx context.Context, req *paginationV1.PagingRequest) (*storeV1.ListStoreResponse, error) {
	// 接口入口日志（GLOBAL.md 日志规范）
	s.log.Infof("【门店管理-门店列表】请求=%s", protoJson(req))
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 剥离自定义过滤键 keyword/status，其余分页/排序参数透传 go-crud
	filter, cleaned := extractStoreListFilter(req)
	return s.repo.List(ctx, cleaned, filter)
}

// Get 查询门店详情（PRD 接口 2；不含验证码类字段）
func (s *StoreService) Get(ctx context.Context, req *storeV1.GetStoreRequest) (*storeV1.Store, error) {
	// 接口入口日志
	s.log.Infof("【门店管理-门店详情】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	return s.repo.Get(ctx, req.GetId())
}

// Create 新建门店（PRD 接口 3）：校验 → 生成首个验证码 → 事务落库 → 补偿式生成二维码成品图
func (s *StoreService) Create(ctx context.Context, req *storeV1.CreateStoreRequest) (*storeV1.CreateStoreResponse, error) {
	// 接口入口日志
	s.log.Infof("【门店管理-新建门店】请求=%s", protoJson(req))
	if req == nil || req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 服务端最终校验（STO-R15）+ 经纬度归一
	if err := validateCreateStore(req.Data); err != nil {
		return nil, err
	}
	normalizeStoreGeo(req.Data)
	// 操作人来自登录态
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.doCreate(ctx, req.Data, operator)
}

// doCreate 执行创建：生成验证码（STO-R06）→ 事务落库（含自动编码）→ 补偿式生成成品图
func (s *StoreService) doCreate(ctx context.Context, storeData *storeV1.Store, operator *authenticationV1.UserTokenPayload) (*storeV1.CreateStoreResponse, error) {
	// 生成首个验证码（加密安全随机源，STO-R07）
	verifyCode, err := qrcodegen.GenerateVerifyCode()
	if err != nil {
		s.log.Errorf("生成验证码失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("生成验证码失败")
	}
	// 事务落库：插入 + 自动编码回填（DD-02）
	result, err := s.repo.Create(ctx, &data.StoreCreateParams{
		Data: storeData, VerifyCode: verifyCode,
		OperatorId: operator.GetUserId(), TenantId: operator.GetTenantId(),
	})
	if err != nil {
		return nil, err
	}
	// 成品图补偿式生成：失败不回滚建店结果（设计文档 §3.3）
	s.generateAndSaveQrImage(ctx, result.Id, storeData.GetName(), verifyCode)
	return &storeV1.CreateStoreResponse{Id: result.Id, Code: result.Code}, nil
}

// Update 编辑门店 / 启用停用（PRD 接口 4/5；updateMask 白名单 + version 乐观锁）
func (s *StoreService) Update(ctx context.Context, req *storeV1.UpdateStoreRequest) (*emptypb.Empty, error) {
	// 接口入口日志
	s.log.Infof("【门店管理-编辑门店】请求=%s", protoJson(req))
	if req == nil || req.Data == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// mask 归一化（code 拒改）+ 涉及字段值校验 + 经纬度归一
	paths, err := normalizeUpdateMask(req.GetUpdateMask().GetPaths())
	if err != nil {
		return nil, err
	}
	if err = validateUpdateFields(req.Data, paths); err != nil {
		return nil, err
	}
	normalizeStoreGeo(req.Data)
	// 操作人来自登录态，执行乐观锁条件更新（BR-06/STO-R18）
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.repo.Update(ctx, &data.StoreUpdateParams{
		Id: req.GetId(), Data: req.Data, MaskPaths: paths,
		Version: req.GetVersion(), OperatorId: operator.GetUserId(),
	}); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// Delete 删除门店（PRD 接口 6）：引用前置校验（STO-R03）→ 逻辑删除（STO-R04）→ 操作审计（BR-03）
func (s *StoreService) Delete(ctx context.Context, req *storeV1.DeleteStoreRequest) (*emptypb.Empty, error) {
	// 接口入口日志
	s.log.Infof("【门店管理-删除门店】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 删除前取详情：存在性校验 + 审计 beforeData
	before, err := s.repo.Get(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	// 引用前置校验：任一引用命中即拒绝
	if err = s.checkStoreReferences(ctx, req.GetId()); err != nil {
		return nil, err
	}
	// 逻辑删除
	if err = s.repo.Delete(ctx, req.GetId(), operator.GetUserId()); err != nil {
		return nil, err
	}
	// 删除动作写操作审计
	s.writeStoreAudit(ctx, buildStoreAudit(auditV1.OperationAuditLog_DELETE, req.GetId(), protoJson(before), ""))
	return &emptypb.Empty{}, nil
}

// checkStoreReferences 聚合执行全部引用校验器（每个校验器内部为聚合计数查询，STO-R03）
func (s *StoreService) checkStoreReferences(ctx context.Context, storeId uint32) error {
	for _, checker := range s.referenceCheckers {
		count, err := checker.CountStoreReferences(ctx, storeId)
		if err != nil {
			s.log.Errorf("门店引用校验失败: checker=%s, err=%s", checker.Name(), err.Error())
			return adminV1.ErrorInternalServerError("删除校验失败")
		}
		// 存在引用即拒绝删除（PRD §5.1 文案表）
		if count > 0 {
			return adminV1.ErrorBadRequest("门店已被活动、账号或业务记录引用，不可删除，可执行停用")
		}
	}
	return nil
}

// generateAndSaveQrImage 渲染成品图并上传 MinIO、回填地址；失败仅记日志（补偿：查看接口懒生成，设计文档 §3.3）
// 返回成功时的图片访问地址，失败返回空串
func (s *StoreService) generateAndSaveQrImage(ctx context.Context, storeId uint32, storeName, verifyCode string) string {
	// 渲染带门店名称落款的成品图（STO-R21）
	pngData, err := qrcodegen.RenderQrPng(qrcodegen.BuildStoreQrContent(storeId, verifyCode), storeName)
	if err != nil {
		s.log.Errorf("渲染门店二维码失败: storeId=%d, err=%s", storeId, err.Error())
		return ""
	}
	// 上传 MinIO：固定对象键覆盖写（DD-06）
	objectName := fmt.Sprintf("store/qrcode/%d.png", storeId)
	_, _, downloadUrl, err := s.minioClient.UploadFile(ctx, oss.ContentTypeToBucketName("image/png"), objectName, "image/png", pngData)
	if err != nil {
		s.log.Errorf("上传门店二维码失败: storeId=%d, err=%s", storeId, err.Error())
		return ""
	}
	// 回填图片地址（补偿写，不递增版本）
	if err = s.repo.UpdateQrImageUrl(ctx, storeId, downloadUrl); err != nil {
		return ""
	}
	return downloadUrl
}

// storeAuditEntry 门店操作审计条目
type storeAuditEntry struct {
	action     auditV1.OperationAuditLog_ActionType // 动作类型
	resourceId uint32                               // 门店ID
	beforeData string                               // 操作前数据（JSON）
	afterData  string                               // 操作后数据（JSON）
}

// buildStoreAudit 组装门店操作审计条目
func buildStoreAudit(action auditV1.OperationAuditLog_ActionType, resourceId uint32, before, after string) *storeAuditEntry {
	return &storeAuditEntry{action: action, resourceId: resourceId, beforeData: before, afterData: after}
}

// writeStoreAudit 写入操作审计日志（BR-03）；审计写入失败仅记错误日志，不阻断业务主流程
func (s *StoreService) writeStoreAudit(ctx context.Context, entry *storeAuditEntry) {
	// 审计操作人取自登录态
	operator, err := auth.FromContext(ctx)
	if err != nil {
		s.log.Errorf("审计取操作人失败: %s", err.Error())
		return
	}
	// 审计前后值落 json 列，空串不是合法 JSON，归一为空对象
	if entry.beforeData == "" {
		entry.beforeData = "{}"
	}
	if entry.afterData == "" {
		entry.afterData = "{}"
	}
	// 组装审计数据并落库
	logData := &auditV1.OperationAuditLog{
		UserId:       trans.Ptr(operator.GetUserId()),
		TenantId:     trans.Ptr(operator.GetTenantId()),
		ResourceType: trans.Ptr("store"),
		ResourceId:   trans.Ptr(fmt.Sprintf("%d", entry.resourceId)),
		Action:       trans.Ptr(entry.action),
		BeforeData:   trans.Ptr(entry.beforeData),
		AfterData:    trans.Ptr(entry.afterData),
		Success:      trans.Ptr(true),
	}
	if err = s.operationLogRepo.Create(ctx, &auditV1.CreateOperationAuditLogRequest{Data: logData}); err != nil {
		s.log.Errorf("写入门店操作审计失败: %s", err.Error())
	}
}

// extractStoreListFilter 解析并剥离分页 query 中的 keyword/status 过滤键
// go-crud query DSL 按列名过滤，而 keyword 是跨名称/编码的 OR 模糊、status 为业务枚举，需前置摘出自行处理
func extractStoreListFilter(req *paginationV1.PagingRequest) (*data.StoreListFilter, *paginationV1.PagingRequest) {
	filter := &data.StoreListFilter{}
	kv := parseQueryMap(req.GetQuery())
	if kv == nil {
		return filter, req
	}
	// 摘出自定义键
	if v, ok := kv["keyword"].(string); ok {
		filter.Keyword = v
		delete(kv, "keyword")
	}
	if v, ok := kv["status"].(string); ok {
		filter.Status = v
		delete(kv, "status")
	}
	return filter, rebuildPagingRequest(req, kv)
}

// parseQueryMap 解析 query JSON；空串或解析失败返回 nil（按无过滤处理，分页参数仍生效）
func parseQueryMap(raw string) map[string]any {
	if raw == "" {
		return nil
	}
	kv := map[string]any{}
	// 解析失败按无过滤处理
	if err := json.Unmarshal([]byte(raw), &kv); err != nil {
		return nil
	}
	return kv
}

// rebuildPagingRequest 以剥离后的 query 重建分页请求（不修改原请求对象；query 位于 filtering_type oneof 内）
func rebuildPagingRequest(req *paginationV1.PagingRequest, kv map[string]any) *paginationV1.PagingRequest {
	cleaned := proto.Clone(req).(*paginationV1.PagingRequest)
	// 剩余过滤键为空时清空过滤条件，否则回写剥离后的 JSON
	if len(kv) == 0 {
		cleaned.FilteringType = nil
		return cleaned
	}
	remainBytes, _ := json.Marshal(kv)
	cleaned.FilteringType = &paginationV1.PagingRequest_Query{Query: string(remainBytes)}
	return cleaned
}

// protoJson 将 proto 消息序列化为 JSON 字符串（入口日志与审计用）
func protoJson(m proto.Message) string {
	if m == nil {
		return "{}"
	}
	return protojson.Format(m)
}

// GetQrCode 查看门店二维码（PRD 接口 7；仅 store:qrcode:view 权限链路返回验证码类字段）
func (s *StoreService) GetQrCode(ctx context.Context, req *storeV1.GetStoreQrCodeRequest) (*storeV1.StoreQrCode, error) {
	// 接口入口日志
	s.log.Infof("【门店管理-查看二维码】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 读取二维码原始信息（存活校验在仓库层）
	row, err := s.repo.GetQrCodeInfo(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	return s.buildQrCodeResponse(ctx, row)
}

// buildQrCodeResponse 组装二维码响应：成品图缺失时懒生成补偿（设计文档 §3.3）+ 操作人姓名回填
func (s *StoreService) buildQrCodeResponse(ctx context.Context, row *ent.Store) (*storeV1.StoreQrCode, error) {
	imageUrl := ptrToString(row.QrImageURL)
	// 成品图缺失（历史上传失败）→ 按当前验证码懒生成
	if imageUrl == "" {
		imageUrl = s.generateAndSaveQrImage(ctx, row.ID, ptrToString(row.Name), ptrToString(row.QrVerifyCode))
		if imageUrl == "" {
			return nil, adminV1.ErrorInternalServerError("二维码图片生成失败，请稍后重试")
		}
	}
	// 组装响应（含操作人姓名，PRD 接口 7）
	return &storeV1.StoreQrCode{
		StoreId:           trans.Ptr(row.ID),
		QrImageUrl:        trans.Ptr(imageUrl),
		VerifyCode:        row.QrVerifyCode,
		QrRefreshedAt:     timeToTimestamp(row.QrRefreshedAt),
		QrRefreshedBy:     row.QrRefreshedBy,
		QrRefreshedByName: trans.Ptr(s.queryUserName(ctx, row.QrRefreshedBy)),
	}, nil
}

// RefreshQrCode 刷新门店验证码（PRD 接口 8）：旧码立即失效 → 重绘成品图 → 新旧码审计（STO-R09）
func (s *StoreService) RefreshQrCode(ctx context.Context, req *storeV1.RefreshStoreQrCodeRequest) (*storeV1.StoreQrCode, error) {
	// 接口入口日志
	s.log.Infof("【门店管理-刷新验证码】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 操作人来自登录态
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 生成新验证码（加密安全随机源，STO-R07）
	newCode, err := qrcodegen.GenerateVerifyCode()
	if err != nil {
		s.log.Errorf("生成验证码失败: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("生成验证码失败")
	}
	return s.doRefreshQrCode(ctx, req.GetId(), newCode, operator.GetUserId())
}

// doRefreshQrCode 执行刷新：原子换码（行锁）→ 补偿式重绘成品图 → 新旧码审计留痕（BR-03/STO-R09）
func (s *StoreService) doRefreshQrCode(ctx context.Context, storeId uint32, newCode string, operatorId uint32) (*storeV1.StoreQrCode, error) {
	// 原子换码：旧码即刻失效（扫码校验只比对当前列值）
	result, err := s.repo.RefreshQrCode(ctx, &data.StoreQrRefreshParams{Id: storeId, NewCode: newCode, OperatorId: operatorId})
	if err != nil {
		return nil, err
	}
	// 重绘成品图（固定对象键覆盖旧图，DD-06；失败走查看接口懒补偿）
	imageUrl := s.generateAndSaveQrImage(ctx, storeId, result.StoreName, newCode)
	// 新旧码审计留痕
	s.writeStoreAudit(ctx, buildStoreAudit(auditV1.OperationAuditLog_UPDATE, storeId,
		fmt.Sprintf(`{"qrVerifyCode":%q}`, result.OldCode), fmt.Sprintf(`{"qrVerifyCode":%q}`, newCode)))
	// 组装响应（刷新时间以服务端当前时间返回）
	return &storeV1.StoreQrCode{
		StoreId:       trans.Ptr(storeId),
		QrImageUrl:    trans.Ptr(imageUrl),
		VerifyCode:    trans.Ptr(newCode),
		QrRefreshedAt: timestamppb.New(time.Now()),
		QrRefreshedBy: trans.Ptr(operatorId),
	}, nil
}

// queryUserName 按用户ID查询显示名（realname > nickname > username 依次回退）；查询失败返回空串不阻断
func (s *StoreService) queryUserName(ctx context.Context, userId *uint32) string {
	// 无操作人直接返回空
	if userId == nil || *userId == 0 {
		return ""
	}
	// 单次按 ID 查询（非循环逐条：本接口仅一个操作人）
	user, err := s.userRepo.Get(ctx, &identityV1.GetUserRequest{QueryBy: &identityV1.GetUserRequest_Id{Id: *userId}})
	if err != nil || user == nil {
		return ""
	}
	// 显示名回退链
	if user.GetRealname() != "" {
		return user.GetRealname()
	}
	if user.GetNickname() != "" {
		return user.GetNickname()
	}
	return user.GetUsername()
}

// timeToTimestamp 时间指针转 proto Timestamp，nil 透传
func timeToTimestamp(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}

// ptrToString 安全解引用字符串指针，nil 返回空串
func ptrToString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
