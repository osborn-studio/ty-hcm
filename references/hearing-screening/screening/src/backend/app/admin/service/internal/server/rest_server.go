package server

import (
	"context"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/go-kratos/kratos/v2/middleware"
	"github.com/go-kratos/kratos/v2/middleware/logging"
	"github.com/go-kratos/kratos/v2/middleware/selector"
	"github.com/go-kratos/kratos/v2/transport/http"

	authz "github.com/tx7do/kratos-authz/middleware"

	swaggerUI "github.com/tx7do/kratos-swagger-ui"

	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"github.com/tx7do/kratos-bootstrap/rpc"

	"go-wind-admin/app/admin/service/cmd/server/assets"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/service"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	auditV1 "go-wind-admin/api/gen/go/audit/service/v1"

	"go-wind-admin/pkg/authorizer"
	appViewer "go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/middleware/auth"
	applogging "go-wind-admin/pkg/middleware/logging"
)

// NewRestMiddleware 创建中间件
func NewRestMiddleware(
	ctx *bootstrap.Context,
	accessTokenChecker auth.AccessTokenChecker,
	authorizer *authorizer.Authorizer,
	apiAuditLogRepo *data.ApiAuditLogRepo,
	loginLogRepo *data.LoginAuditLogRepo,
) []middleware.Middleware {
	var ms []middleware.Middleware
	ms = append(ms, logging.Server(ctx.GetLogger()))

	ms = append(ms, applogging.Server(
		applogging.WithWriteApiLogFunc(func(ctx context.Context, data *auditV1.ApiAuditLog) error {
			// TODO 如果系统的负载比较小，可以同步写入数据库，否则，建议使用异步方式，即投递进队列。
			return apiAuditLogRepo.Create(ctx, &auditV1.CreateApiAuditLogRequest{Data: data})
		}),
		applogging.WithWriteLoginLogFunc(func(ctx context.Context, data *auditV1.LoginAuditLog) error {
			// TODO 如果系统的负载比较小，可以同步写入数据库，否则，建议使用异步方式，即投递进队列。
			return loginLogRepo.Create(ctx, &auditV1.CreateLoginAuditLogRequest{Data: data})
		}),
	))

	// add white list for authentication.
	rpc.AddWhiteList(
		adminV1.OperationAuthenticationServiceLogin,
		adminV1.OperationAuthenticationServiceGenerateCaptcha,
		adminV1.OperationAuthenticationServiceVerifyCaptcha,
		adminV1.OperationAuthenticationServiceRefreshToken,
		// 门店员工独立登录（不依赖 admin auth，无需 JWT）
		adminV1.OperationStoreStaffServiceLogin,
		// 设备文件上传走 API Key 鉴权（handler 内校验），豁免 JWT
		OperationDeviceFileServiceUpload,
	)

	ms = append(ms, selector.Server(
		auth.Server(
			auth.WithAccessTokenChecker(accessTokenChecker),
			auth.WithInjectMetadata(false),
			auth.WithInjectEnt(true),
		),
		authz.Server(authorizer.Engine()),
	).
		Match(rpc.NewRestWhiteListMatcher()).
		Build(),
	)

	return ms
}

// NewRestServer new an REST server.
func NewRestServer(
	ctx *bootstrap.Context,

	middlewares []middleware.Middleware,
	authorizer *authorizer.Authorizer,

	authenticationService *service.AuthenticationService,
	loginPolicyService *service.LoginPolicyService,

	portalService *service.AdminPortalService,
	taskService *service.TaskService,

	fileService *service.FileService,
	fileTransferService *service.FileTransferService,

	dictTypeService *service.DictTypeService,
	dictEntryService *service.DictEntryService,
	languageService *service.LanguageService,

	tenantService *service.TenantService,
	userService *service.UserService,
	userProfileService *service.UserProfileService,
	roleService *service.RoleService,
	positionService *service.PositionService,
	orgUnitService *service.OrgUnitService,

	menuService *service.MenuService,
	apiService *service.ApiService,
	permissionService *service.PermissionService,
	permissionGroupService *service.PermissionGroupService,
	permissionAuditLogService *service.PermissionAuditLogService,
	policyEvaluationLogService *service.PolicyEvaluationLogService,

	loginAuditLogService *service.LoginAuditLogService,
	apiAuditLogService *service.ApiAuditLogService,
	operationAuditLogService *service.OperationAuditLogService,
	dataAccessAuditLogService *service.DataAccessAuditLogService,

	internalMessageService *service.InternalMessageService,
	internalMessageCategoryService *service.InternalMessageCategoryService,
	internalMessageRecipientService *service.InternalMessageRecipientService,

	storeService *service.StoreService,
	storeUserService *service.StoreUserService,
	storeStaffService *service.StoreStaffService,

	// VER 门店核销模块服务（绑定驱动可见性 D-01 + 核销闭环）
	verificationService *service.VerificationService,

	// QUE 问卷模块服务
	problemService *service.ProblemService,
	problemTagService *service.ProblemTagService,
	questionnaireService *service.QuestionnaireService,

	// DEV 设备文件模块服务
	deviceFileService *service.DeviceFileService,

	// DAT 检测数据管理模块服务
	datSubjectService *service.DatSubjectService,
	datTestResultService *service.DatTestResultService,
	datSessionBindingService *service.DatSessionBindingService,
	datExportService *service.DatExportService,

	// RPT 检测报告管理模块服务
	rptReportService *service.RptReportService,

	// TST 听力测试模块服务
	tstTestTypeService *service.TstTestTypeService,
	tstTestItemService *service.TstTestItemService,
	tstTestComboService *service.TstTestComboService,
	activityService *service.ActivityService,
	followUpService *service.FollowUpService,

	// 医生端服务(计划 367700)
	doctorService *service.DoctorService,

	// HOM 首页数据看板服务(计划 812433)
	homeService *service.HomeService,

) (*http.Server, error) {
	cfg := ctx.GetConfig()

	if cfg == nil || cfg.Server == nil || cfg.Server.Rest == nil {
		return nil, nil
	}

	srv, err := rpc.CreateRestServer(cfg,
		middlewares...,
	)
	if err != nil {
		return nil, err
	}

	apiService.RegisterRouteWalker(srv)

	adminV1.RegisterAuthenticationServiceHTTPServer(srv, authenticationService)

	adminV1.RegisterUserProfileServiceHTTPServer(srv, userProfileService)

	adminV1.RegisterAdminPortalServiceHTTPServer(srv, portalService)
	adminV1.RegisterTaskServiceHTTPServer(srv, taskService)
	adminV1.RegisterLoginPolicyServiceHTTPServer(srv, loginPolicyService)

	adminV1.RegisterDictTypeServiceHTTPServer(srv, dictTypeService)
	adminV1.RegisterDictEntryServiceHTTPServer(srv, dictEntryService)
	adminV1.RegisterLanguageServiceHTTPServer(srv, languageService)

	adminV1.RegisterApiServiceHTTPServer(srv, apiService)
	adminV1.RegisterMenuServiceHTTPServer(srv, menuService)
	adminV1.RegisterPermissionServiceHTTPServer(srv, permissionService)
	adminV1.RegisterPermissionGroupServiceHTTPServer(srv, permissionGroupService)
	adminV1.RegisterPolicyEvaluationLogServiceHTTPServer(srv, policyEvaluationLogService)
	adminV1.RegisterPermissionAuditLogServiceHTTPServer(srv, permissionAuditLogService)

	adminV1.RegisterUserServiceHTTPServer(srv, adminV1.RedactedUserServiceServer(&userServiceServerAdapter{UserServiceHTTPServer: userService}, nil))
	adminV1.RegisterOrgUnitServiceHTTPServer(srv, orgUnitService)
	adminV1.RegisterRoleServiceHTTPServer(srv, roleService)
	adminV1.RegisterPositionServiceHTTPServer(srv, positionService)
	adminV1.RegisterTenantServiceHTTPServer(srv, tenantService)

	adminV1.RegisterLoginAuditLogServiceHTTPServer(srv, loginAuditLogService)
	adminV1.RegisterApiAuditLogServiceHTTPServer(srv, apiAuditLogService)
	adminV1.RegisterOperationAuditLogServiceHTTPServer(srv, operationAuditLogService)
	adminV1.RegisterDataAccessAuditLogServiceHTTPServer(srv, dataAccessAuditLogService)

	adminV1.RegisterFileServiceHTTPServer(srv, fileService)

	// 注册文件传输服务，用于处理文件上传下载等功能
	// TODO 它不能够使用代码生成器生成的Handler，需要手动注册。代码生成器生成的Handler无法处理文件上传下载的请求。
	// 但，代码生成器生成代码可以提供给OpenAPI使用。
	registerFileTransferServiceHandler(srv, fileTransferService)

	adminV1.RegisterInternalMessageServiceHTTPServer(srv, internalMessageService)
	adminV1.RegisterInternalMessageCategoryServiceHTTPServer(srv, internalMessageCategoryService)
	adminV1.RegisterInternalMessageRecipientServiceHTTPServer(srv, internalMessageRecipientService)

	// 注册门店管理服务（STO 模块）
	adminV1.RegisterStoreServiceHTTPServer(srv, storeService)
	// 注册门店用户管理服务（STO 绑定驱动可见性 D-01 前置）
	adminV1.RegisterStoreUserServiceHTTPServer(srv, storeUserService)
	// 注册门店员工管理服务（独立账号体系，对齐物业端 property_staff 模式）
	adminV1.RegisterStoreStaffServiceHTTPServer(srv, storeStaffService)
	// 注册门店核销管理服务（VER 模块）
	adminV1.RegisterVerificationServiceHTTPServer(srv, verificationService)
	registerVerificationLookupHandler(srv, verificationService)

	// 注册 QUE 问卷模块 HTTP server(/admin/v1/que/*)
	adminV1.RegisterProblemServiceHTTPServer(srv, problemService)
	adminV1.RegisterProblemTagServiceHTTPServer(srv, problemTagService)
	adminV1.RegisterQuestionnaireServiceHTTPServer(srv, questionnaireService)

	// 注册设备文件管理服务（设备采集通道 + 后台管理查询）
	adminV1.RegisterDeviceFileServiceHTTPServer(srv, deviceFileService)
	registerDeviceUploadHandler(srv, deviceFileService)

	// 注册 DAT 检测数据管理模块 HTTP server(/admin/v1/dat/*)
	adminV1.RegisterDatSubjectServiceHTTPServer(srv, datSubjectService)
	adminV1.RegisterDatTestResultServiceHTTPServer(srv, datTestResultService)
	adminV1.RegisterDatSessionBindingServiceHTTPServer(srv, datSessionBindingService)
	adminV1.RegisterDatExportServiceHTTPServer(srv, datExportService)

	// 注册 RPT 检测报告管理模块 HTTP server(/admin/v1/reports*)与 PDF 下载文件流路由
	adminV1.RegisterRptReportServiceHTTPServer(srv, rptReportService)
	registerRptReportDownloadHandler(srv, rptReportService)

	// 注册 TST 听力测试模块 HTTP server(/admin/v1/tst/*)
	adminV1.RegisterTstTestTypeServiceHTTPServer(srv, tstTestTypeService)
	adminV1.RegisterTstTestItemServiceHTTPServer(srv, tstTestItemService)
	adminV1.RegisterTstTestComboServiceHTTPServer(srv, tstTestComboService)
	adminV1.RegisterActivityServiceHTTPServer(srv, activityService)
	// 注册 FOL 回访预约模块 HTTP server（/admin/v1/followups*）
	adminV1.RegisterFollowUpServiceHTTPServer(srv, followUpService)
	// 启动活动状态机定时流转（ACT-R03，每天北京 00:00 一次，跨租户 SystemViewer 扫描）
	activityService.StartStatusTransitionLoop(ctx.Context())

	// 注册医生端服务 HTTP server(/admin/v1/doctor/*)
	adminV1.RegisterDoctorServiceHTTPServer(srv, doctorService)
	// 耳镜 PDF multipart 上传路由（须在生成注册之后，覆盖同路径的 JSON handler；计划 203834 任务 0007）
	registerDoctorOtoscopyUploadHandler(srv, doctorService)

	// 注册首页数据看板服务 HTTP server(/admin/v1/home/*)
	adminV1.RegisterHomeServiceHTTPServer(srv, homeService)

	if cfg.GetServer().GetRest().GetEnableSwagger() {
		swaggerUI.RegisterSwaggerUIServerWithOption(
			srv,
			swaggerUI.WithTitle("GoWind Admin"),
			swaggerUI.WithMemoryData(assets.OpenApiData, "yaml"),
		)
	}

	if authorizer != nil {
		if err = authorizer.ResetPolicies(appViewer.NewSystemViewerContext(ctx.Context())); err != nil {
			log.Errorf("reset policies error: %v", err)
		}
	}

	return srv, nil
}

// userServiceServerAdapter 将 UserServiceHTTPServer 桥接为 UserServiceServer，
// 使其可以被 RedactedUserServiceServer 包装以实现 HTTP 路径的脱敏。
type userServiceServerAdapter struct {
	adminV1.UnsafeUserServiceServer
	adminV1.UserServiceHTTPServer
}
