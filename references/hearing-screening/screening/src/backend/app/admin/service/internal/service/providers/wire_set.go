//go:build wireinject
// +build wireinject

//go:generate go run github.com/google/wire/cmd/wire

// This file defines the dependency injection ProviderSet for the data layer and contains no business logic.
// The build tag `wireinject` excludes this source from normal `go build` and final binaries.
// Run `go generate ./...` or `go run github.com/google/wire/cmd/wire` to regenerate the Wire output (e.g. `wire_gen.go`), which will be included in final builds.
// Keep provider constructors here only; avoid init-time side effects or runtime logic in this file.

package providers

import (
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/app/admin/service/internal/service/mobile"

	"github.com/google/wire"
)

// ProviderSet is the Wire provider set for service layer.
var ProviderSet = wire.NewSet(
	service.NewAuthenticationService,
	service.NewUserService,
	service.NewMenuService,
	service.NewAdminPortalService,
	service.NewTaskService,
	service.NewRoleService,
	service.NewOrgUnitService,
	service.NewPositionService,
	service.NewDictTypeService,
	service.NewDictEntryService,
	service.NewLanguageService,
	service.NewLoginAuditLogService,
	service.NewApiAuditLogService,
	service.NewFileService,
	service.NewTenantService,
	service.NewInternalMessageService,
	service.NewInternalMessageCategoryService,
	service.NewInternalMessageRecipientService,
	service.NewLoginPolicyService,
	service.NewUserProfileService,
	service.NewUserCredentialService,
	service.NewApiService,
	service.NewPermissionService,
	service.NewPermissionGroupService,
	service.NewPolicyEvaluationLogService,
	service.NewPermissionAuditLogService,
	service.NewDataAccessAuditLogService,
	service.NewOperationAuditLogService,
	service.NewFileTransferService,
	service.NewStoreService,
	service.NewStoreUserService,      // STO 门店用户管理（绑定驱动可见性 D-01）
	service.NewStoreStaffService,     // STO 门店员工独立账号（对齐物业端 property_staff 模式）
	service.NewVerificationService,   // VER 门店核销管理

	// QUE 问卷模块服务(3 个)+ act_dat_enabled flag provider
	service.NewProblemService,
	service.NewProblemTagService,
	service.NewQuestionnaireService,
	service.ProvideActDatEnabled,

	// DEV 设备文件模块服务(API Key 白名单 + 受试记录关联器 + 服务)
	service.NewDeviceAPIKeyStore,
	service.NewSubjectRecordMatcher,
	service.NewDeviceFileService,

	// DAT 检测数据管理模块服务(计划 220945;列结构装配器为计划 555193 契约补齐)
	service.NewDatColumnAssembler,
	service.NewDatSubjectService,
	service.NewDatTestResultService,
	service.NewDatSessionBindingService,
	service.NewDatBackfillService,
	service.NewDatExportService,

	// RPT 检测报告管理模块服务(计划 805779)
	service.NewRptSummaryAssembler,
	service.NewRptReportService,

	// TST 听力测试模块服务
	service.NewTstTestTypeService,
	service.NewTstTestItemService,
	service.NewTstTestComboService,

	// ACT 听筛活动管理模块服务
	service.NewActivityService,

	// 医生端服务(计划 367700)
	service.NewDoctorService,

	// HOM 首页数据看板服务(计划 812433)
	service.NewHomeService,

	// FOL 回访预约管理模块服务（管理端 FollowUpService + 核销码 service + 券 service M2）
	service.NewFolVerifyCodeService,
	service.NewFolCouponService,
	service.NewFollowUpService,

	// 移动端服务
	mobile.NewMobileWechatAuthService,
	mobile.NewSurveyService,
	mobile.NewSubjectService,
	mobile.NewStoreService,
	mobile.NewFolMobileService,
)
