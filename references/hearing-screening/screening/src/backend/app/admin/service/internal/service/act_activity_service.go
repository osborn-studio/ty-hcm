package service

import (
	"context"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"github.com/redis/go-redis/v9"
	"google.golang.org/protobuf/types/known/emptypb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	actV1 "go-wind-admin/api/gen/go/act/service/v1"
	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/pkg/middleware/auth"
	"go-wind-admin/pkg/oss"
)

// ActivityService 听筛活动管理服务（ACT 模块，PRD act-activity-management-prd.md，设计 act-db-and-flow.md）
// M1 CRUD 在本文件实现；发布/关闭/QR/协办门店/快照查看在 0005/0006 增量实现（其余方法暂由嵌入的
// UnimplementedActivityServiceHTTPServer 提供 501 占位）。
type ActivityService struct {
	adminV1.ActivityServiceHTTPServer

	activityRepo *data.ActivityRepo
	storeRepo    *data.ActivityStoreRepo
	snapshotRepo *data.ActSnapshotRepo
	rdb          *redis.Client // activityCode 取号（Redis INCR）
	// 快照深拷贝来源（QUE/TST 只读）
	questionnaireRepo     *data.QuestionnaireRepo
	questionnaireItemRepo *data.QuestionnaireItemRepo
	problemRepo           *data.ProblemRepo
	tstTestComboRepo      *data.TstTestComboRepo
	tstTestComboItemRepo  *data.TstTestComboItemRepo
	tstTestItemRepo       *data.TstTestItemRepo
	// 二维码成品图 + 操作人姓名回填
	minioClient *oss.MinIOClient
	userRepo    data.UserRepo
	// 优惠券（M2）
	couponRepo *data.ActCouponRepo
	log        *log.Helper
}

// NewActivityService 创建活动管理服务（构造函数豁免 ≤4 参数红线，对齐 QUE/STO 决策）
func NewActivityService(
	ctx *bootstrap.Context,
	activityRepo *data.ActivityRepo,
	storeRepo *data.ActivityStoreRepo,
	snapshotRepo *data.ActSnapshotRepo,
	rdb *redis.Client,
	questionnaireRepo *data.QuestionnaireRepo,
	questionnaireItemRepo *data.QuestionnaireItemRepo,
	problemRepo *data.ProblemRepo,
	tstTestComboRepo *data.TstTestComboRepo,
	tstTestComboItemRepo *data.TstTestComboItemRepo,
	tstTestItemRepo *data.TstTestItemRepo,
	minioClient *oss.MinIOClient,
	userRepo data.UserRepo,
	couponRepo *data.ActCouponRepo,
) *ActivityService {
	return &ActivityService{
		activityRepo:          activityRepo,
		storeRepo:             storeRepo,
		snapshotRepo:          snapshotRepo,
		rdb:                   rdb,
		questionnaireRepo:     questionnaireRepo,
		questionnaireItemRepo: questionnaireItemRepo,
		problemRepo:           problemRepo,
		tstTestComboRepo:      tstTestComboRepo,
		tstTestComboItemRepo:  tstTestComboItemRepo,
		tstTestItemRepo:       tstTestItemRepo,
		minioClient:           minioClient,
		userRepo:              userRepo,
		couponRepo:            couponRepo,
		log:                   ctx.NewLoggerHelper("service/activity"),
	}
}

// List 活动列表（PRD 接口 1；过滤：name 模糊、status 多选、场次区间；不含验证码明文）
func (s *ActivityService) List(ctx context.Context, req *paginationV1.PagingRequest) (*actV1.ListActivityResponse, error) {
	s.log.Infof("【活动管理-活动列表】请求=%s", protoJson(req))
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	filter, cleaned := extractActivityListFilter(req)
	return s.activityRepo.List(ctx, cleaned, filter)
}

// Get 活动详情（PRD 接口 2；不含验证码明文）
func (s *ActivityService) Get(ctx context.Context, req *actV1.GetActivityRequest) (*actV1.Activity, error) {
	s.log.Infof("【活动管理-活动详情】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	return s.activityRepo.Get(ctx, req.GetId())
}

// Create 新建活动（草稿；PRD 接口 3）：校验 -> Redis 取号生成 activityCode -> 落库（默认 DRAFT）
func (s *ActivityService) Create(ctx context.Context, req *actV1.CreateActivityRequest) (*actV1.CreateActivityResponse, error) {
	s.log.Infof("【活动管理-新建活动】请求=%s", protoJson(req))
	if req == nil || req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 业务校验：测试组合必填 + 场次时间区间（前移发布校验到草稿阶段）
	if err = validateActivityComboRequired(req.Data); err != nil {
		return nil, err
	}
	if err = validateActivitySessionRange(req.Data); err != nil {
		return nil, err
	}
	// activityCode 取号 + 落库（DB 唯一索引兜底，冲突重试 ≤3）
	for attempt := 0; attempt < 3; attempt++ {
		code, gErr := generateActivityCode(ctx, s.rdb, time.Now())
		if gErr != nil {
			s.log.Errorf("生成活动编码失败: %s", gErr.Error())
			return nil, adminV1.ErrorInternalServerError("生成活动编码失败")
		}
		result, cErr := s.activityRepo.Create(ctx, &data.ActivityCreateParams{
			Data: req.Data, Code: code,
			OperatorId: operator.GetUserId(), TenantId: operator.GetTenantId(),
		})
		if cErr == nil {
			return &actV1.CreateActivityResponse{Id: result.Id, Code: result.Code}, nil
		}
		// 编码冲突（极低概率）-> 重试取号
		if strings.Contains(cErr.Error(), "活动编码已存在") {
			continue
		}
		return nil, cErr
	}
	return nil, adminV1.ErrorInternalServerError("生成活动编码失败")
}

// Update 编辑活动（PRD 接口 4；updateMask + version 乐观锁；按状态拦截不可改字段，ACT-R06）
func (s *ActivityService) Update(ctx context.Context, req *actV1.UpdateActivityRequest) (*emptypb.Empty, error) {
	s.log.Infof("【活动管理-编辑活动】请求=%s", protoJson(req))
	if req == nil || req.Data == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	paths, err := normalizeActivityUpdateMask(req.GetUpdateMask().GetPaths())
	if err != nil {
		return nil, err
	}
	// 状态守卫：已发布后场次/问卷/组合不可改（ACT-R06）
	if err = s.guardEditableFields(ctx, req.GetId(), paths); err != nil {
		return nil, err
	}
	// 业务校验：测试组合必填 + 场次时间区间（半更新场景按 mask 回填当前详情整体校验）
	if err = s.validateActivityUpdate(ctx, req.GetId(), req.Data, paths); err != nil {
		return nil, err
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.activityRepo.Update(ctx, &data.ActivityUpdateParams{
		Id: req.GetId(), Data: req.Data, MaskPaths: paths,
		Version: req.GetVersion(), OperatorId: operator.GetUserId(),
	}); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// guardEditableFields 已发布后不可改字段守卫：场次/问卷/组合在非草稿态拒绝（ACT-R06）
func (s *ActivityService) guardEditableFields(ctx context.Context, id uint32, paths []string) error {
	// 无锁定字段在 mask 中则无需校验
	if !maskTouchesLockedFields(paths) {
		return nil
	}
	activity, err := s.activityRepo.Get(ctx, id)
	if err != nil {
		return err
	}
	// 草稿态可自由编辑
	if activity.GetStatus() == actV1.Activity_DRAFT {
		return nil
	}
	return adminV1.ErrorBadRequest("活动发布后场次/问卷/测试组合不可修改")
}

// maskTouchesLockedFields 判断 mask 是否触及发布后锁定字段
func maskTouchesLockedFields(paths []string) bool {
	for _, p := range paths {
		switch p {
		case "startDate", "endDate", "questionnaireId", "testComboId":
			return true
		}
	}
	return false
}

// Delete 删除活动（PRD 接口 5；仅草稿态可删，ACT-R07）
func (s *ActivityService) Delete(ctx context.Context, req *actV1.DeleteActivityRequest) (*emptypb.Empty, error) {
	s.log.Infof("【活动管理-删除活动】请求=%s", protoJson(req))
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 仅草稿可删：取详情校验状态
	activity, err := s.activityRepo.Get(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	if activity.GetStatus() != actV1.Activity_DRAFT {
		return nil, adminV1.ErrorBadRequest("仅草稿态活动可删除")
	}
	if err = s.activityRepo.Delete(ctx, req.GetId(), operator.GetUserId()); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// extractActivityListFilter 剥离活动列表自定义过滤键（name/status/startDateFrom/To），其余透传 go-crud
func extractActivityListFilter(req *paginationV1.PagingRequest) (*data.ActivityListFilter, *paginationV1.PagingRequest) {
	filter := &data.ActivityListFilter{}
	kv := parseQueryMap(req.GetQuery())
	if kv == nil {
		return filter, req
	}
	if v, ok := kv["name"].(string); ok {
		filter.Keyword = v
		delete(kv, "name")
	}
	// status 多选：兼容逗号分隔串或数组
	if v, ok := kv["status"].(string); ok && v != "" {
		filter.Statuses = strings.Split(v, ",")
		delete(kv, "status")
	} else if arr, ok := kv["status"].([]any); ok {
		for _, a := range arr {
			if s, ok := a.(string); ok {
				filter.Statuses = append(filter.Statuses, s)
			}
		}
		delete(kv, "status")
	}
	// 场次开始时间区间（RFC3339/ISO 日期）
	if v, ok := kv["startDateFrom"].(string); ok && v != "" {
		if t, pErr := time.Parse(time.RFC3339, v); pErr == nil {
			filter.StartDateFrom = &t
		}
		delete(kv, "startDateFrom")
	}
	if v, ok := kv["startDateTo"].(string); ok && v != "" {
		if t, pErr := time.Parse(time.RFC3339, v); pErr == nil {
			filter.StartDateTo = &t
		}
		delete(kv, "startDateTo")
	}
	return filter, rebuildPagingRequest(req, kv)
}
