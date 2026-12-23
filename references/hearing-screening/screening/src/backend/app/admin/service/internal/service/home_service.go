package service

import (
	"context"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	authenticationV1 "go-wind-admin/api/gen/go/authentication/service/v1"
	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	homeV1 "go-wind-admin/api/gen/go/home/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/pkg/constants"
	"go-wind-admin/pkg/middleware/auth"
)

// HomeService 首页数据看板服务（HOM 计划 812433 任务 0004）。
// 只读聚合，按 D-01 三态收敛可见性：主办方全量 / 店员本店（活动级）/ 店员未绑定提示态。
// 不写入任何业务数据，所有聚合只读；购机本期恒 0（VER-03 未做，RD-03）。
type HomeService struct {
	adminV1.HomeServiceHTTPServer

	log              *log.Helper
	homeRepo         *data.HomeRepo
	storeUserService *StoreUserService
}

// NewHomeService 构造首页看板服务（注入 HomeRepo + StoreUserService 绑定驱动可见性）。
func NewHomeService(
	ctx *bootstrap.Context,
	homeRepo *data.HomeRepo,
	storeUserService *StoreUserService,
) *HomeService {
	return &HomeService{
		log:              ctx.NewLoggerHelper("home/dashboard"),
		homeRepo:         homeRepo,
		storeUserService: storeUserService,
	}
}

// GetDashboard 看板概览：当日/当月/累计三指标（受试/核销/购机）+ 可见范围 scope。
// 路由 GET /admin/v1/home/dashboard；裸 proto JSON 响应（无信封，对齐后台 REST）。
func (s *HomeService) GetDashboard(ctx context.Context, req *homeV1.GetDashboardRequest) (*homeV1.GetDashboardResponse, error) {
	// 入口日志（GLOBAL 日志规范）
	s.log.WithContext(ctx).Infof("【首页看板-概览】请求=%+v", req)

	// 取操作人（含租户/角色/管理员标志）
	operator, err := auth.FromContext(ctx)
	if err != nil {
		s.log.WithContext(ctx).Errorf("获取操作人信息失败: %v", err)
		return nil, adminV1.ErrorUnauthorized("未认证")
	}

	// 解析可见范围（三态）+ 是否聚合
	scope, activityIDs, aggregate := s.resolveScope(ctx, operator)
	resp := &homeV1.GetDashboardResponse{
		Today:            &homeV1.MetricSet{},
		ThisMonth:        &homeV1.MetricSet{},
		Total:            &homeV1.MetricSet{},
		PurchaseDisabled: true, // 购机本期未度量（VER-03 未上线，RD-03）
		Scope:            scope,
	}
	// 店员未绑定→保持空指标提示态（不聚合）
	if !aggregate {
		return resp, nil
	}

	// 聚合（主办方全量 nil / 店员本店 activityIDs）
	stats, err := s.homeRepo.GetDashboard(ctx, operator.GetTenantId(), activityIDs)
	if err != nil {
		s.log.WithContext(ctx).Errorf("看板聚合失败: %v", err)
		return nil, adminV1.ErrorInternalServerError("看板数据查询失败")
	}
	resp.Today = metricSet(stats.TodaySubjects, stats.TodayVerifications)
	resp.ThisMonth = metricSet(stats.MonthSubjects, stats.MonthVerifications)
	resp.Total = metricSet(stats.TotalSubjects, stats.TotalVerifications)
	return resp, nil
}

// GetLocationDistribution 检测地点分布（HOM-04）：按活动地点聚合已检测人次。
// 路由 GET /admin/v1/home/location-distribution；可见性三态同 GetDashboard。
func (s *HomeService) GetLocationDistribution(ctx context.Context, req *homeV1.GetLocationDistributionRequest) (*homeV1.GetLocationDistributionResponse, error) {
	// 入口日志（GLOBAL 日志规范）
	s.log.WithContext(ctx).Infof("【首页看板-地点分布】请求=%+v", req)

	// 取操作人 + 可见范围（三态，复用 GetDashboard 的 resolveScope）
	operator, err := auth.FromContext(ctx)
	if err != nil {
		s.log.WithContext(ctx).Errorf("获取操作人信息失败: %v", err)
		return nil, adminV1.ErrorUnauthorized("未认证")
	}
	_, activityIDs, aggregate := s.resolveScope(ctx, operator)

	resp := &homeV1.GetLocationDistributionResponse{Points: []*homeV1.LocationPoint{}}
	// 未绑定店员→空（不聚合）
	if !aggregate {
		return resp, nil
	}

	// 聚合地点散点
	points, err := s.homeRepo.GetLocationDistribution(ctx, operator.GetTenantId(), activityIDs)
	if err != nil {
		s.log.WithContext(ctx).Errorf("地点分布聚合失败: %v", err)
		return nil, adminV1.ErrorInternalServerError("地点分布查询失败")
	}
	for _, p := range points {
		resp.Points = append(resp.Points, &homeV1.LocationPoint{
			PlaceName:   p.PlaceName,
			Longitude:   p.Longitude,
			Latitude:    p.Latitude,
			TestedCount: uint64(p.TestedCount),
		})
	}
	return resp, nil
}

// resolveScope 解析可见范围三态（RD-05/OQ-8）。
// 返回 (scope, activityIDs, aggregate)：aggregate=false 表示未绑定店员→空指标提示态。
// 主办方→全量(activityIDs=nil)；店员有绑定→本店(activityIDs=协办活动集合)；店员未绑定→提示态。
func (s *HomeService) resolveScope(ctx context.Context, op *authenticationV1.UserTokenPayload) (scope *homeV1.DashboardScope, activityIDs []uint32, aggregate bool) {
	// 主办方（含超管 + tenant:organizer）→全量
	if isHomeMainOrganizer(op) {
		return &homeV1.DashboardScope{Role: "organizer", StoreBound: false, StoreId: 0}, nil, true
	}
	// 店员：按门店绑定收敛（D-01）
	storeId, found, err := s.storeUserService.GetUserActiveStoreId(ctx, op.GetUserId())
	if err != nil || !found {
		// 未绑定或查询异常→提示态（空指标，不聚合）
		return &homeV1.DashboardScope{Role: "clerk", StoreBound: false, StoreId: 0}, nil, false
	}
	// 有绑定→反查门店协办活动集合（本店范围；空集合→repo 计 0）
	ids, err := s.homeRepo.ListActivityIDsByStore(ctx, storeId)
	if err != nil {
		s.log.WithContext(ctx).Errorf("反查门店协办活动失败 storeId=%d: %v", storeId, err)
		return &homeV1.DashboardScope{Role: "clerk", StoreBound: true, StoreId: storeId}, []uint32{}, true
	}
	return &homeV1.DashboardScope{Role: "clerk", StoreBound: true, StoreId: storeId}, ids, true
}

// isHomeMainOrganizer 判定主办方/超管（HOM 专用，隔离 VER 既有 isMainOrganizer，DR-04/OQ-8 方案A）。
// 全量可见角色集：超管(platform:admin/tenant:manager) + 业务主办方(tenant:organizer)。
// 注：IsPlatformAdmin/IsTenantAdmin 标志在本仓从未赋值（仅 VER 与本处读取，恒 false），
// 故判定以角色码为准（op.GetRoles() 来自角色表 role.code，token 构建时写入 Roles）。
func isHomeMainOrganizer(op *authenticationV1.UserTokenPayload) bool {
	if op == nil {
		return false
	}
	// 全量可见角色集合
	fullScopeRoles := map[string]struct{}{
		constants.PlatformAdminRoleCode:   {}, // platform:admin 平台超管
		constants.TenantAdminRoleCode:     {}, // tenant:manager 租户管理员
		constants.TenantOrganizerRoleCode: {}, // tenant:organizer 主办方(ROLE-A)
	}
	for _, r := range op.GetRoles() {
		if _, ok := fullScopeRoles[r]; ok {
			return true
		}
	}
	return false
}


// metricSet 构造单项指标集（受试/核销人次；购机本期恒 0）。
func metricSet(subjects, verifications int64) *homeV1.MetricSet {
	return &homeV1.MetricSet{
		Subjects:     uint64(subjects),
		Verifications: uint64(verifications),
		Purchases:    0,
	}
}
