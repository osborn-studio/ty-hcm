//go:build wireinject
// +build wireinject

//go:generate go run github.com/google/wire/cmd/wire

// This file defines the dependency injection ProviderSet for the data layer and contains no business logic.
// The build tag `wireinject` excludes this source from normal `go build` and final binaries.
// Run `go generate ./...` or `go run github.com/google/wire/cmd/wire` to regenerate the Wire output (e.g. `wire_gen.go`), which will be included in final builds.
// Keep provider constructors here only; avoid init-time side effects or runtime logic in this file.

package providers

import (
	"github.com/google/wire"

	"go-wind-admin/app/admin/service/internal/data"

	"go-wind-admin/pkg/authorizer"
)

// CommonProviderSet 公共数据层 Provider（不含 ClientType，由各入口单独提供）
var CommonProviderSet = wire.NewSet(
	data.NewRedisClient,
	data.NewEntClient,
	data.NewMinIoClient,

	data.NewAuthorizerProvider,
	data.NewAuthenticator,
	authorizer.NewAuthorizer,
	data.NewTokenChecker,

	data.NewPasswordCrypto,
	data.NewCaptcha,

	data.NewUserTokenCache,

	data.NewDictTypeRepo,
	data.NewDictEntryRepo,
	data.NewDictEntryI18nRepo,
	data.NewLanguageRepo,

	data.NewTaskRepo,
	data.NewLoginPolicyRepo,

	data.NewOrgUnitRepo,
	data.NewPositionRepo,
	data.NewTenantRepo,

	data.NewUserRepo,
	data.NewUserCredentialRepo,
	data.NewUserOrgUnitRepo,
	data.NewUserPositionRepo,
	data.NewUserRoleRepo,

	data.NewRoleRepo,
	data.NewRoleMetadataRepo,
	data.NewRolePermissionRepo,

	data.NewMembershipRepo,
	data.NewMembershipOrgUnitRepo,
	data.NewMembershipPositionRepo,
	data.NewMembershipRoleRepo,

	data.NewApiRepo,
	data.NewMenuRepo,

	data.NewPermissionRepo,
	data.NewPermissionGroupRepo,
	data.NewPermissionApiRepo,
	data.NewPermissionMenuRepo,
	data.NewPermissionAuditLogRepo,
	data.NewPolicyEvaluationLogRepo,

	data.NewLoginAuditLogRepo,
	data.NewApiAuditLogRepo,
	data.NewOperationAuditLogRepo,
	data.NewDataAccessAuditLogRepo,

	data.NewFileRepo,

	data.NewStoreRepo,
	data.NewStoreReferenceCheckers,
	data.NewStoreUserRepo,    // STO 店员-门店绑定（D-01 绑定驱动可见性，VER 首落地）
	data.NewStoreStaffRepo,   // STO 门店员工独立账号（对齐物业端 property_staff 模式）
	data.NewVerificationRepo, // VER 核销留痕

	data.NewInternalMessageRepo,
	data.NewInternalMessageCategoryRepo,
	data.NewInternalMessageRecipientRepo,

	// QUE 问卷模块仓储(5 个)
	data.NewProblemRepo,
	data.NewProblemTagRepo,
	data.NewProblemTagRelationRepo,
	data.NewQuestionnaireRepo,
	data.NewQuestionnaireItemRepo,

	// DEV 设备文件模块仓储
	data.NewDeviceFileRepo,

	// TST 听力测试模块仓储
	data.NewTstTestTypeRepo,
	data.NewTstTestItemRepo,
	data.NewTstTestComboRepo,
	data.NewTstTestComboItemRepo,

	// ACT 听筛活动模块仓储
	data.NewActivityRepo,
	data.NewActivityStoreRepo,
	data.NewActSnapshotRepo,
	data.NewActCouponRepo,

	// FOL 回访预约模块仓储（旅程状态宿主 + 回访留痕 append-only + 券发放记录 M2）
	data.NewFolSubjectJourneyRepo,
	data.NewFolFollowUpRepo,
	data.NewFolCouponIssueRepo,

	// 微信小程序
	data.NewWechatMiniConfig,
	data.NewWechatMiniClient,

	// C 端 survey 问卷模块(受试者签到/答卷 repo)
	data.NewSubjectRepo,
	data.NewSubjectAnswerRepo,

	// DAT 检测数据管理模块仓储(计划 220945)
	data.NewTestResultRepo,
	data.NewExportTaskRepo,

	// Doctor 医生端模块仓储(计划 788048 任务 0001)
	data.NewDoctorRepo,

	// HOM 首页数据看板模块仓储(计划 812433 任务 0003)
	data.NewHomeRepo,

	// Doctor 医生端活动适配仓储(计划 614626 任务 0001)
	data.NewDoctorActivityRepo,

	// RPT 检测报告管理模块仓储(计划 805779)
	data.NewRptReportRepo,
	// 耳镜 PDF 报告存档仓储(计划 203834 任务 0007)
	data.NewRptOtoscopyReportRepo,
)

// ProviderSet 管理端数据层 ProviderSet（ClientType = admin）
var ProviderSet = wire.NewSet(
	CommonProviderSet,
	data.NewClientType,
)

// MobileProviderSet 移动端数据层 ProviderSet（ClientType = app）
var MobileProviderSet = wire.NewSet(
	CommonProviderSet,
	data.NewMobileClientType,
)
