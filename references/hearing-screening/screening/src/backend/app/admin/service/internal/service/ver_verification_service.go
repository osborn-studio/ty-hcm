package service

import (
	"context"
	"fmt"
	"strings"
	"regexp"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/redis/go-redis/v9"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/timestamppb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	auditV1 "go-wind-admin/api/gen/go/audit/service/v1"
	authenticationV1 "go-wind-admin/api/gen/go/authentication/service/v1"
	folV1 "go-wind-admin/api/gen/go/fol/service/v1"
	identityV1 "go-wind-admin/api/gen/go/identity/service/v1"
	verV1 "go-wind-admin/api/gen/go/ver/service/v1"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/middleware/auth"
)

// 防刷配置（VER-R33；本期常量，后续可提为系统配置项）
const (
	verFailThreshold = 10 // 连续失败达此值锁定
	verLockMinutes   = 10 // 锁定时长（分钟）
)

// verifyCodeRegex 核销码格式：8 位纯数字（BR-04）
var verifyCodeRegex = regexp.MustCompile(`^[0-9]{8}$`)

// VerificationService 门店核销管理服务（VER 模块，PRD ver-store-verification-prd.md §7.1 接口 1~5）。
// 核销原子事务（INSERT VERIFICATION + FOL MarkVerified 同 tx，设计 §4.1）+ 绑定驱动可见性（D-01）+ 防刷（VER-R33）。
// 跨模块经 service 注入：FOL（核销码反查/名单/状态推进/候选门店）、STO（绑定门店）；禁 repo 跨包 import FOL/STO ent。
// 核销留痕 sys_ver_verifications append-only 即 BR-03 审计载体（operate_by/at/force_verify/actual_store 完整留痕）。
type VerificationService struct {
	adminV1.VerificationServiceHTTPServer

	log *log.Helper

	verRepo           *data.VerificationRepo    // 核销留痕
	folService        *FollowUpService          // FOL 契约（GetJourneyByVerifyCode/ListAppointedByActivityStore/MarkVerifiedInTx/ListCandidateStores）
	storeUserService  *StoreUserService         // STO 绑定（GetUserActiveStoreId 绑定驱动可见性）
	activityStoreRepo *data.ActivityStoreRepo   // 门店名称 enrichment（GetStoreBriefsByIDs，复用 ACT 能力）
	activityRepo      *data.ActivityRepo        // 活动名称 enrichment（待核销名单展示活动场次）
	subjectRepo       *data.SubjectRepo         // 受试者编号 enrichment（ListByIDs）
	userRepo          data.UserRepo             // 手机号/姓名 enrichment（ListUsersByIds）
	rdb               *redis.Client             // 防刷失败计数 + 锁定（VER-R33）
	operationLogRepo  *data.OperationAuditLogRepo // 操作审计日志（核销/强制核销 BR-03/§9.4）
}

// NewVerificationService 创建门店核销管理服务（构造函数豁免 ≤4 参数红线，对齐 FollowUpService/ActivityService）
func NewVerificationService(
	ctx *bootstrap.Context,
	verRepo *data.VerificationRepo,
	folService *FollowUpService,
	storeUserService *StoreUserService,
	activityStoreRepo *data.ActivityStoreRepo,
	activityRepo *data.ActivityRepo,
	subjectRepo *data.SubjectRepo,
	userRepo data.UserRepo,
	rdb *redis.Client,
	operationLogRepo *data.OperationAuditLogRepo,
) *VerificationService {
	return &VerificationService{
		log:               ctx.NewLoggerHelper("service/ver"),
		verRepo:           verRepo,
		folService:        folService,
		storeUserService:  storeUserService,
		activityStoreRepo: activityStoreRepo,
		activityRepo:      activityRepo,
		subjectRepo:       subjectRepo,
		userRepo:          userRepo,
		rdb:               rdb,
		operationLogRepo:  operationLogRepo,
	}
}

// Verify 门店核销（VER-02 正常核销，设计 §4.1；原子事务 + 幂等 + 防刷 + 绑定驱动门店匹配）。
func (s *VerificationService) Verify(ctx context.Context, req *verV1.VerifyVerificationRequest) (*verV1.VerifyVerificationResponse, error) {
	return s.doVerify(ctx, req.GetVerifyCode(), false, "")
}

// ForceVerify 强制核销（VER-02 §5.9.1；仅主办方，跑错店场景，留痕实际门店）。
func (s *VerificationService) ForceVerify(ctx context.Context, req *verV1.ForceVerifyVerificationRequest) (*verV1.VerifyVerificationResponse, error) {
	s.log.Infof("【核销管理-强制核销】请求=verifyCode=****,actualStoreId=%d", req.GetActualVerifyStoreId())
	// 服务端主办方校验（VER-R09，defense-in-depth：RBAC 权限点 verification:force 之外加角色校验，防权限点未 seed 时店员越权）
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	if !isMainOrganizer(operator) {
		return nil, adminV1.ErrorForbidden("无操作权限")
	}
	// actualVerifyStoreId 必传（强制核销须指定实际到店门店）
	if req.GetActualVerifyStoreId() == 0 {
		return nil, adminV1.ErrorBadRequest("请选择核销门店")
	}
	return s.doForceVerify(ctx, req.GetVerifyCode(), req.GetActualVerifyStoreId(), req.GetRemark())
}

// doVerify 正常核销核心（绑定驱动门店匹配）。
func (s *VerificationService) doVerify(ctx context.Context, code string, force bool, remark string) (*verV1.VerifyVerificationResponse, error) {
	s.log.Infof("【核销管理-核销】请求=verifyCode=****,force=%v", force)
	// ① 核销码格式校验（VER-R17）
	if !verifyCodeRegex.MatchString(code) {
		s.incrVerifyFail(ctx, operatorIdFromCtx(ctx))
		return nil, adminV1.ErrorBadRequest("核销码格式非法")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// ② 防刷预检（Redis 锁定，故障降级放行）
	if s.isVerifyLocked(ctx, operator.GetUserId()) {
		return nil, adminV1.ErrorBadRequest("核销失败次数过多，请稍后再试")
	}
	// ③ 核销码反查（FOL 契约，VER-R01）
	journey, err := s.folService.GetJourneyByVerifyCode(ctx, code)
	if err != nil {
		// 核销码无效（未命中）计防刷失败
		s.incrVerifyFail(ctx, operator.GetUserId())
		return nil, err
	}
	appointedStoreId := journey.GetAppointedStoreId()
	// ④ 校验顺序（VER-R02）：verifyCodeStatus 优先于 journeyStatus
	switch journey.GetVerifyCodeStatus() {
	case folV1.VerifyCodeStatus_VERIFIED:
		// 幂等命中：2xx + alreadyVerified=true，不写留痕、不计防刷（VER-R06）
		return s.buildVerifyResponse(ctx, journey, appointedStoreId, true)
	case folV1.VerifyCodeStatus_NONE:
		s.incrVerifyFail(ctx, operator.GetUserId())
		return nil, adminV1.ErrorBadRequest("该受试者尚未预约，请先在回访模块补录预约")
	case folV1.VerifyCodeStatus_INACTIVE:
		s.incrVerifyFail(ctx, operator.GetUserId())
		return nil, adminV1.ErrorBadRequest("核销码无效或已失效")
	}
	// ACTIVE 但 journey 非已预约（数据异常）
	if journey.GetJourneyStatus() != folV1.SubjectJourney_APPOINTED {
		s.incrVerifyFail(ctx, operator.GetUserId())
		return nil, adminV1.ErrorBadRequest("该受试者不在待核销状态")
	}
	// ⑤ 门店匹配（绑定驱动，VER-R03/R04）
	verifyStoreId, err := s.resolveNormalVerifyStore(ctx, operator, journey.GetActivityId(), appointedStoreId)
	if err != nil {
		s.incrVerifyFail(ctx, operator.GetUserId())
		return nil, err
	}
	// ⑥ 核销原子事务（INSERT VERIFICATION + FOL MarkVerified 同 tx，设计 §4.1）
	operatedAt := time.Now()
	alreadyVerified, err := s.runVerifyTx(ctx, journey, code, verifyStoreId, false, remark, operator.GetUserId(), operatedAt)
	if err != nil {
		return nil, err
	}
	// 核销成功写审计日志（BR-03/§9.4；幂等命中 alreadyVerified=true 不写）
	if !alreadyVerified {
		s.writeVerifyAudit(ctx, buildVerifyAudit(false, journey.GetId(), verifyStoreId))
	}
	// ⑦ 返回核销结果（幂等 alreadyVerified 区分）
	return s.buildVerifyResponse(ctx, journey, verifyStoreId, alreadyVerified)
}

// doForceVerify 强制核销核心（仅主办方，跑错店场景，actualStoreId 为实际到店门店）。
func (s *VerificationService) doForceVerify(ctx context.Context, code string, actualStoreId uint32, remark string) (*verV1.VerifyVerificationResponse, error) {
	s.log.Infof("【核销管理-强制核销核心】verifyCode=****,actualStoreId=%d", actualStoreId)
	// ① 核销码格式校验（VER-R17）
	if !verifyCodeRegex.MatchString(code) {
		s.incrVerifyFail(ctx, operatorIdFromCtx(ctx))
		return nil, adminV1.ErrorBadRequest("核销码格式非法")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// ② 防刷预检
	if s.isVerifyLocked(ctx, operator.GetUserId()) {
		return nil, adminV1.ErrorBadRequest("核销失败次数过多，请稍后再试")
	}
	// ③ 核销码反查（FOL 契约）
	journey, err := s.folService.GetJourneyByVerifyCode(ctx, code)
	if err != nil {
		s.incrVerifyFail(ctx, operator.GetUserId())
		return nil, err
	}
	// ④ 校验顺序（VER-R02）
	switch journey.GetVerifyCodeStatus() {
	case folV1.VerifyCodeStatus_VERIFIED:
		return s.buildVerifyResponse(ctx, journey, actualStoreId, true)
	case folV1.VerifyCodeStatus_NONE:
		s.incrVerifyFail(ctx, operator.GetUserId())
		return nil, adminV1.ErrorBadRequest("该受试者尚未预约，请先在回访模块补录预约")
	case folV1.VerifyCodeStatus_INACTIVE:
		s.incrVerifyFail(ctx, operator.GetUserId())
		return nil, adminV1.ErrorBadRequest("核销码无效或已失效")
	}
	if journey.GetJourneyStatus() != folV1.SubjectJourney_APPOINTED {
		s.incrVerifyFail(ctx, operator.GetUserId())
		return nil, adminV1.ErrorBadRequest("该受试者不在待核销状态")
	}
	// ⑤ 强制核销：actualStoreId 须 != 预约门店（门店匹配无需强制，VER-R24）
	if journey.GetAppointedStoreId() == actualStoreId {
		// G6：强制核销校验失败计入防刷（防主办方账号滥用枚举）
		s.incrVerifyFail(ctx, operator.GetUserId())
		return nil, adminV1.ErrorBadRequest("门店匹配，无需强制核销")
	}
	// ⑥ 实际到店门店须 ∈ 本活动协办门店启用态（VER-R24）
	if err := s.assertStoreInActivity(ctx, journey.GetActivityId(), actualStoreId); err != nil {
		return nil, err
	}
	// ⑦ 核销原子事务
	operatedAt := time.Now()
	alreadyVerified, err := s.runVerifyTx(ctx, journey, code, actualStoreId, true, remark, operator.GetUserId(), operatedAt)
	if err != nil {
		return nil, err
	}
	if !alreadyVerified {
		s.writeVerifyAudit(ctx, buildVerifyAudit(true, journey.GetId(), actualStoreId))
	}
	return s.buildVerifyResponse(ctx, journey, actualStoreId, alreadyVerified)
}

// verifyAuditEntry 核销操作审计条目
type verifyAuditEntry struct {
	force       bool                          // 是否强制核销
	resourceId  uint32                        // 受试记录ID
	actualStore uint32                        // 实际核销门店
}

// buildVerifyAudit 组装核销审计条目（B-2）
func buildVerifyAudit(force bool, resourceId, actualStore uint32) *verifyAuditEntry {
	return &verifyAuditEntry{force: force, resourceId: resourceId, actualStore: actualStore}
}

// writeVerifyAudit 写核销操作审计（BR-03/§9.4；审计失败仅记日志，不阻断业务，对标 writeStoreAudit）
func (s *VerificationService) writeVerifyAudit(ctx context.Context, entry *verifyAuditEntry) {
	operator, err := auth.FromContext(ctx)
	if err != nil {
		s.log.Errorf("审计取操作人失败: %s", err.Error())
		return
	}
	// 动作：强制核销=UPDATE，正常核销=CREATE
	action := auditV1.OperationAuditLog_CREATE
	if entry.force {
		action = auditV1.OperationAuditLog_UPDATE
	}
	after := fmt.Sprintf(`{"subjectRecordId":%d,"actualVerifyStoreId":%d,"forceVerify":%v}`, entry.resourceId, entry.actualStore, entry.force)
	logData := &auditV1.OperationAuditLog{
		UserId:       trans.Ptr(operator.GetUserId()),
		TenantId:     trans.Ptr(operator.GetTenantId()),
		ResourceType: trans.Ptr("verification"),
		ResourceId:   trans.Ptr(fmt.Sprintf("%d", entry.resourceId)),
		Action:       trans.Ptr(action),
		BeforeData:   trans.Ptr("{}"),
		AfterData:    trans.Ptr(after),
		Success:      trans.Ptr(true),
	}
	if err = s.operationLogRepo.Create(ctx, &auditV1.CreateOperationAuditLogRequest{Data: logData}); err != nil {
		s.log.Errorf("写入核销操作审计失败: %s", err.Error())
	}
}

// resolveNormalVerifyStore 正常核销门店解析（绑定驱动，活动维度校验）：
//   - 有绑定：校验绑定门店 ∈ 活动协办门店集合（支持同一活动多门店互核），在则返回预约门店
//   - 无绑定 + 主办方：校验预约门店 ∈ 活动协办门店，不在则返回错误
//   - 无绑定 + 非主办方：直接使用预约门店
func (s *VerificationService) resolveNormalVerifyStore(ctx context.Context, operator *authenticationV1.UserTokenPayload, activityId, appointedStoreId uint32) (uint32, error) {
	bindingStoreId, bound, err := s.storeUserService.GetUserActiveStoreId(ctx, operator.GetUserId())
	if err != nil {
		// 绑定查询异常降级为"无绑定"（按主办方处理，不阻断核销）
		s.log.Errorf("查询店员绑定门店失败 userId=%d: %s", operator.GetUserId(), err.Error())
	}
	if bound {
		// 有绑定：校验绑定门店 ∈ 活动协办门店集合（活动维度，支持同活动跨店核销，VER-R03 放宽）
		if err := s.assertStoreInActivity(ctx, activityId, bindingStoreId); err != nil {
			return 0, adminV1.ErrorBadRequest("当前门店不在该活动协办门店列表中")
		}
		return appointedStoreId, nil
	}
	// 无绑定 + 主办方：校验预约门店 ∈ 活动协办门店
	if isMainOrganizer(operator) {
		if err := s.assertStoreInActivity(ctx, activityId, appointedStoreId); err != nil {
			return 0, adminV1.ErrorBadRequest("该门店不在协办门店列表中")
		}
	}
	// 无绑定（主办方已校验/非主办方）：直接使用预约门店
	return appointedStoreId, nil
}

// runVerifyTx 核销原子事务：MarkVerifiedInTx（条件更新 journey+verifyCodeStatus）+ InsertInTx（留痕）。CV-06 解耦：不再批量核销券（券核销独立走 CV-02）。
// 返回 alreadyVerified：true=已被他人核销（affected=0，不写留痕，空提交）；false=本次核销成功。
func (s *VerificationService) runVerifyTx(ctx context.Context, journey *folV1.SubjectJourney, code string, actualStoreId uint32, force bool, remark string, operatorId uint32, operatedAt time.Time) (bool, error) {
	alreadyVerified := false
	err := data.WithTx(ctx, s.verRepo.Client().Client(), func(tx *ent.Tx) error {
		// ① 条件更新 journey APPOINTED→VERIFIED + verifyCodeStatus→VERIFIED（FOL 契约，同 tx）
		affected, err := s.folService.MarkVerifiedInTx(ctx, tx, journey.GetId(), journey.GetVersion(), operatorId)
		if err != nil {
			return err
		}
		// affected=0：已被他人核销（幂等），不写留痕，空提交
		if !affected {
			alreadyVerified = true
			return nil
		}
		// ② 写核销留痕（append-only，BR-03）
		if err := s.verRepo.InsertInTx(ctx, tx, &data.VerificationInsertParams{
			SubjectRecordId:     journey.GetId(),
			ActivityId:          journey.GetActivityId(),
			VerifyCode:          code,
			AppointedStoreId:    journey.GetAppointedStoreId(),
			ActualVerifyStoreId: actualStoreId,
			ForceVerify:         force,
			OperatedBy:          operatorId,
			OperatedAt:          operatedAt,
			TenantId:            journey.GetTenantId(),
			Remark:              remark,
		}); err != nil {
			return err
		}
		// ③ 已移除（CV-06 解耦）：原批量标记优惠券 ISSUED→USED 删除——券核销独立走 CV-02 扫券码
		return nil
	})
	return alreadyVerified, err
}

// buildVerifyResponse 组装核销响应（enrichment：subjectNo + 门店名称；幂等 alreadyVerified）
func (s *VerificationService) buildVerifyResponse(ctx context.Context, journey *folV1.SubjectJourney, actualStoreId uint32, alreadyVerified bool) (*verV1.VerifyVerificationResponse, error) {
	subjectNo, _ := s.resolveSubjectBrief(ctx, journey.GetSubjectId())
	appointedName, actualName := s.resolveStoreNames(ctx, journey.GetAppointedStoreId(), actualStoreId)
	return &verV1.VerifyVerificationResponse{
		SubjectRecordId:       trans.Ptr(journey.GetId()),
		SubjectNo:             trans.Ptr(subjectNo),
		AppointedStoreId:      trans.Ptr(journey.GetAppointedStoreId()),
		AppointedStoreName:    trans.Ptr(appointedName),
		ActualVerifyStoreId:   trans.Ptr(actualStoreId),
		ActualVerifyStoreName: trans.Ptr(actualName),
		OperatedAt:            timestamppb.Now(),
		VerifyCodeStatus:      trans.Ptr("VERIFIED"),
		AlreadyVerified:       trans.Ptr(alreadyVerified),
	}, nil
}

// ListPending 待核销名单（VER-01；绑定驱动：有绑定→本店 APPOINTED，无绑定→全量，VER-R12）。
func (s *VerificationService) ListPending(ctx context.Context, req *paginationV1.PagingRequest) (*verV1.ListPendingVerificationResponse, error) {
	s.log.Infof("【核销管理-待核销名单】请求=%s", pagingLog(req))
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// activityId 可选：>0 按活动收敛；==0 全量（前端可按需过滤）
	activityId := extractActivityId(req)
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 绑定驱动：有绑定→绑定门店收敛；无绑定（主办方）→前端 storeId（B-1，0=全量）
	storeId, found, _ := s.storeUserService.GetUserActiveStoreId(ctx, operator.GetUserId())
	if !found {
		storeId = extractStoreId(req)
	}
	// FOL 契约查 APPOINTED 旅程
	journeys, err := s.folService.ListAppointedByActivityStore(ctx, activityId, storeId)
	if err != nil {
		return nil, err
	}
	// 批量 enrichment：subjectNo/手机号脱敏/门店名称
	items := s.buildPendingItems(ctx, journeys)
	// B-4：keyword（subjectNo/手机号）+ 预约时间区间 后过滤（内存，单门店数据量可控 G5）
	items = filterPendingItems(items, extractKeyword(req), extractTimeRange(req))
	// 注：本期按绑定门店全量+内存过滤返回（G5，单门店数据量可控）；如需 DB 级分页可在 FOL 契约补 paging
	return &verV1.ListPendingVerificationResponse{Items: items, Total: uint64(len(items))}, nil
}

// buildPendingItems 批量组装待核销名单项（复用 FOL 包级 helper：collectSubjectIds/buildSubjectMap/collectWechatUserIds；一次性 IN 禁逐条）
func (s *VerificationService) buildPendingItems(ctx context.Context, journeys []*folV1.SubjectJourney) []*verV1.PendingVerification {
	if len(journeys) == 0 {
		return nil
	}
	// 批量取受试者签到（subject_id → subject_no + wechat_user_id）
	subjects, err := s.subjectRepo.ListByIDs(ctx, collectSubjectIds(journeys))
	if err != nil {
		s.log.Errorf("批量查受试者失败: %s", err.Error())
	}
	subjectMap := buildSubjectMap(subjects)
	// 批量取用户手机号（wechat_user_id → mobile）
	mobileMap, _ := s.verResolveMobileMap(ctx, collectWechatUserIds(subjectMap))
	// 批量取门店名称（复用 ACT ActivityStoreRepo.GetStoreBriefsByIDs）
	storeIds := make([]uint32, 0, len(journeys))
	for _, j := range journeys {
		storeIds = append(storeIds, j.GetAppointedStoreId())
	}
	storeBriefs, _ := s.activityStoreRepo.GetStoreBriefsByIDs(ctx, storeIds)
	// 批量取活动名称（activity_id → name）
	activityIds := collectActivityIds(journeys)
	activityNameMap := s.verResolveActivityNames(ctx, activityIds)
	// 组装
	items := make([]*verV1.PendingVerification, 0, len(journeys))
	for _, j := range journeys {
		item := &verV1.PendingVerification{
			SubjectRecordId:    trans.Ptr(j.GetId()),
			AppointedStoreId:   trans.Ptr(j.GetAppointedStoreId()),
			AppointmentTime:    j.GetAppointmentTime(),
			AppointmentSlot:    trans.Ptr(j.GetAppointmentSlot()),
			VerifyCodeStatus:   trans.Ptr(verifyCodeStatusToString(j.GetVerifyCodeStatus())),
			AppointedStoreName: trans.Ptr(lookupStoreName(storeBriefs, j.GetAppointedStoreId())),
			ActivityId:         trans.Ptr(j.GetActivityId()),
			ActivityName:       trans.Ptr(activityNameMap[j.GetActivityId()]),
		}
		// subject_no + 手机号脱敏（经 subject_id → subject → wechat_user_id → mobile）
		if j.SubjectId != nil {
			if sb := subjectMap[*j.SubjectId]; sb != nil {
				item.SubjectNo = trans.Ptr(sb.subjectNo)
				item.Phone = trans.Ptr(maskPhone(mobileMap[sb.wechatUserId]))
			}
		}
		items = append(items, item)
	}
	return items
}

// ListRecords 核销记录列表（VER-R30；append-only，绑定驱动可见性：有绑定→本店，无绑定→全量）。
func (s *VerificationService) ListRecords(ctx context.Context, req *paginationV1.PagingRequest) (*verV1.ListVerificationResponse, error) {
	s.log.Infof("【核销管理-核销记录】请求=%s", pagingLog(req))
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	filter, cleaned := extractVerificationListFilter(req)
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 绑定驱动：请求未指定 storeId 时，有绑定→强制覆盖为本店；无绑定→全量（ActualVerifyStoreId=0）
	if filter.ActualVerifyStoreId == 0 {
		storeId, found, _ := s.storeUserService.GetUserActiveStoreId(ctx, operator.GetUserId())
		if found {
			filter.ActualVerifyStoreId = storeId
		}
	}
	resp, err := s.verRepo.List(ctx, cleaned, filter)
	if err != nil {
		return nil, err
	}
	// enrichment：核销店员姓名（门店名称按 ID 展示，前端可解析；VERIFICATION DTO 不冗余门店名）
	s.enrichRecords(ctx, resp.GetItems())
	return resp, nil
}

// enrichRecords 批量补全核销记录的展示字段（店员姓名/门店名称/受试者ID；一次性 IN，禁逐条查询）。
func (s *VerificationService) enrichRecords(ctx context.Context, items []*verV1.Verification) {
	if len(items) == 0 {
		return
	}
	// 三类 enrichment 各自批量取数后回填，互不依赖可独立降级
	s.enrichRecordOperatorNames(ctx, items)
	s.enrichRecordStoreNames(ctx, items)
	s.enrichRecordSubjectNo(ctx, items)
}

// enrichRecordOperatorNames 批量补全核销店员姓名（operated_by → realname/nickname，降级空串）
func (s *VerificationService) enrichRecordOperatorNames(ctx context.Context, items []*verV1.Verification) {
	// 收集操作人ID（IN 查询重复值无害）
	operatorIds := make([]uint32, 0, len(items))
	for _, it := range items {
		operatorIds = append(operatorIds, it.GetOperatedBy())
	}
	users, _ := s.userRepo.ListUsersByIds(ctx, operatorIds)
	userNameMap := buildUserNameMap(users)
	// 回填店员姓名
	for _, it := range items {
		it.OperatedByName = trans.Ptr(userNameMap[it.GetOperatedBy()])
	}
}

// enrichRecordStoreNames 批量补全预约/实际核销门店名称（store_id → 名称，降级空串）
func (s *VerificationService) enrichRecordStoreNames(ctx context.Context, items []*verV1.Verification) {
	// 合并收集预约门店 + 实际核销门店ID（IN 查询重复值无害）
	storeIds := make([]uint32, 0, len(items)*2)
	for _, it := range items {
		storeIds = append(storeIds, it.GetAppointedStoreId(), it.GetActualVerifyStoreId())
	}
	briefs, _ := s.activityStoreRepo.GetStoreBriefsByIDs(ctx, storeIds)
	// 回填两类门店名称
	for _, it := range items {
		it.AppointedStoreName = trans.Ptr(lookupStoreName(briefs, it.GetAppointedStoreId()))
		it.ActualVerifyStoreName = trans.Ptr(lookupStoreName(briefs, it.GetActualVerifyStoreId()))
	}
}

// enrichRecordSubjectNo 批量补全受试者编号（record_id → journey → subject_id → subject.subject_no，降级空串）
func (s *VerificationService) enrichRecordSubjectNo(ctx context.Context, items []*verV1.Verification) {
	// 第一跳：受试记录ID → subject_id（经 FOL 旅程，批量 IN）
	recordIds := make([]uint32, 0, len(items))
	for _, it := range items {
		recordIds = append(recordIds, it.GetSubjectRecordId())
	}
	subjectIdMap, _ := s.folService.MapSubjectIdByRecordIds(ctx, recordIds)
	// 第二跳：subject_id → subject_no（经 subject 仓储，批量 IN）
	subjectIds := make([]uint32, 0, len(subjectIdMap))
	for _, sid := range subjectIdMap {
		subjectIds = append(subjectIds, sid)
	}
	subjects, _ := s.subjectRepo.ListByIDs(ctx, subjectIds)
	subjectNoMap := buildSubjectMap(subjects)
	// 回填受试者编号（两跳 map 任一未命中即降级空串）
	for _, it := range items {
		var no string
		if sb := subjectNoMap[subjectIdMap[it.GetSubjectRecordId()]]; sb != nil {
			no = sb.subjectNo
		}
		it.SubjectNo = trans.Ptr(no)
	}
}

// GetCandidateStores 协办门店候选（主办方核销选门店；复用 FOL ListCandidateStores）。
func (s *VerificationService) GetCandidateStores(ctx context.Context, req *verV1.GetCandidateStoresRequest) (*verV1.ListCandidateStoresResponse, error) {
	s.log.Infof("【核销管理-候选门店】请求=%s", protoJson(req))
	if req == nil || req.GetActivityId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 复用 FOL 协办门店候选能力（activityId 为 plain uint32）
	folResp, err := s.folService.ListCandidateStores(ctx, &folV1.ListCandidateStoresRequest{ActivityId: req.GetActivityId()})
	if err != nil {
		return nil, err
	}
	// 映射 folV1.CandidateStore(id/name/code) → verV1.CandidateStore
	items := make([]*verV1.CandidateStore, 0, len(folResp.GetItems()))
	for _, c := range folResp.GetItems() {
		items = append(items, &verV1.CandidateStore{
			Id:   c.Id,
			Name: c.Name,
			Code: c.Code,
		})
	}
	return &verV1.ListCandidateStoresResponse{Items: items}, nil
}

// CountByTenantActivityStore 核销数量统计（按租户/场次/门店聚合；暴露给 HOM 漏斗 service 注入，G3；storeId==0 全门店）
func (s *VerificationService) CountByTenantActivityStore(ctx context.Context, tenantId, activityId, storeId uint32) (int64, error) {
	return s.verRepo.CountByTenantActivityStore(ctx, tenantId, activityId, storeId)
}

// ==================== 防刷（VER-R33，Redis INCR + 锁定 + 故障降级）====================

// isVerifyLocked 防刷锁定预检（Redis 故障降级为放行，不阻断核销业务）
func (s *VerificationService) isVerifyLocked(ctx context.Context, userId uint32) bool {
	if s.rdb == nil {
		return false
	}
	v, err := s.rdb.Get(ctx, verLockKey(userId)).Result()
	if err != nil {
		return false // Redis 故障/未命中 → 降级放行
	}
	return v != ""
}

// incrVerifyFail 核销失败计数（INCR 原子递增 + 首次设 TTL；达阈值设锁定标记；Redis 故障静默跳过）
func (s *VerificationService) incrVerifyFail(ctx context.Context, userId uint32) {
	if s.rdb == nil || userId == 0 {
		return
	}
	key := verFailKey(userId)
	n, err := s.rdb.Incr(ctx, key).Result()
	if err != nil {
		s.log.Errorf("防刷失败计数 Redis 故障 userId=%d: %s", userId, err.Error())
		return
	}
	if n == 1 {
		_ = s.rdb.Expire(ctx, key, verLockMinutes*time.Minute).Err()
	}
	if n >= verFailThreshold {
		_ = s.rdb.Set(ctx, verLockKey(userId), "1", verLockMinutes*time.Minute).Err()
	}
}

func verFailKey(uid uint32) string { return fmt.Sprintf("ver:verify:fail:%d", uid) }
func verLockKey(uid uint32) string { return fmt.Sprintf("ver:verify:lock:%d", uid) }

// ==================== 辅助：enrichment / 解析 ====================

// resolveSubjectBrief 单条 subject_no（核销响应 enrichment；复用批量方法避免单条查）
func (s *VerificationService) resolveSubjectBrief(ctx context.Context, subjectId uint32) (string, string) {
	if subjectId == 0 {
		return "", ""
	}
	subjects, err := s.subjectRepo.ListByIDs(ctx, []uint32{subjectId})
	if err != nil || len(subjects) == 0 {
		return "", ""
	}
	sb := subjects[0]
	mobileMap, _ := s.verResolveMobileMap(ctx, []uint32{sb.WechatUserID})
	return sb.SubjectNo, mobileMap[sb.WechatUserID]
}

// verResolveMobileMap 批量 wechat_user_id → mobile（identity 域 ListUsersByIds，一次性 IN；VER 自有 userRepo）
func (s *VerificationService) verResolveMobileMap(ctx context.Context, userIds []uint32) (map[uint32]string, error) {
	out := make(map[uint32]string, len(userIds))
	if len(userIds) == 0 {
		return out, nil
	}
	users, err := s.userRepo.ListUsersByIds(ctx, userIds)
	if err != nil {
		s.log.Errorf("批量查询用户失败: %s", err.Error())
		return out, nil // enrichment 降级空，不阻断主流程
	}
	for _, u := range users {
		if u.Id != nil && u.Mobile != nil {
			out[*u.Id] = *u.Mobile
		}
	}
	return out, nil
}

// resolveStoreNames 取预约门店名 + 实际核销门店名（批量降级空串）
func (s *VerificationService) resolveStoreNames(ctx context.Context, appointedStoreId, actualStoreId uint32) (string, string) {
	ids := make([]uint32, 0, 2)
	if appointedStoreId != 0 {
		ids = append(ids, appointedStoreId)
	}
	if actualStoreId != 0 {
		ids = append(ids, actualStoreId)
	}
	if len(ids) == 0 {
		return "", ""
	}
	briefs, err := s.activityStoreRepo.GetStoreBriefsByIDs(ctx, ids)
	if err != nil {
		return "", ""
	}
	return lookupStoreName(briefs, appointedStoreId), lookupStoreName(briefs, actualStoreId)
}

// extractActivityId 从分页 query 解析 activityId（VER-01 名单场次过滤）
func extractActivityId(req *paginationV1.PagingRequest) uint32 {
	return extractUint32FromQuery(req, "activityId")
}

// extractStoreId 从分页 query 解析 storeId（主办方名单门店过滤，B-1）
func extractStoreId(req *paginationV1.PagingRequest) uint32 {
	return extractUint32FromQuery(req, "storeId")
}

// extractUint32FromQuery 从分页 query 只读提取 uint32 字段（兼容 JSON 数字 float64 和字符串）
func extractUint32FromQuery(req *paginationV1.PagingRequest, key string) uint32 {
	kv := parseQueryMap(req.GetQuery())
	if kv == nil {
		return 0
	}
	return toUint32(kv[key])
}

// toUint32 将 query 值解析为 uint32（兼容 JSON 数字 float64 与字符串；不可解析或缺失返 0）
func toUint32(raw any) uint32 {
	switch v := raw.(type) {
	case float64:
		return uint32(v)
	case string:
		return parseUint32Safe(v)
	}
	return 0
}

// takeUint32Query 取出并删除 query 中的 uint32 键（兼容 JSON 数字 float64 与字符串）。
// 键存在即从 kv 剥离，杜绝残留 camelCase 键下推至 go-crud 通用过滤（实体列名为 snake_case，
// 不匹配会致 SQL 报错 500）；未命中或不可解析返 0。
func takeUint32Query(kv map[string]any, key string) uint32 {
	raw, exists := kv[key]
	if !exists {
		return 0
	}
	delete(kv, key)
	return toUint32(raw)
}

// extractKeyword 从分页 query 解析关键字（受试者编号/手机号，B-4）
func extractKeyword(req *paginationV1.PagingRequest) string {
	kv := parseQueryMap(req.GetQuery())
	if kv == nil {
		return ""
	}
	if v, ok := kv["keyword"].(string); ok {
		return v
	}
	return ""
}

// timeRange 预约时间区间（B-4；零值表示该侧不过滤）
type timeRange struct {
	from time.Time
	to   time.Time
}

// extractTimeRange 从分页 query 解析预约时间区间（RFC3339，B-4）
func extractTimeRange(req *paginationV1.PagingRequest) timeRange {
	tr := timeRange{}
	kv := parseQueryMap(req.GetQuery())
	if kv == nil {
		return tr
	}
	if v, ok := kv["appointmentTimeFrom"].(string); ok && v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			tr.from = t
		}
	}
	if v, ok := kv["appointmentTimeTo"].(string); ok && v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			tr.to = t
		}
	}
	return tr
}

// filterPendingItems 内存过滤待核销名单（keyword 命中 subjectNo/手机号；时间区间，B-4）
func filterPendingItems(items []*verV1.PendingVerification, keyword string, tr timeRange) []*verV1.PendingVerification {
	if keyword == "" && tr.from.IsZero() && tr.to.IsZero() {
		return items
	}
	out := make([]*verV1.PendingVerification, 0, len(items))
	for _, it := range items {
		// 关键字：匹配受试者编号或手机号（手机号为脱敏值，末几位可命中）
		if keyword != "" {
			if !strings.Contains(it.GetSubjectNo(), keyword) && !strings.Contains(it.GetPhone(), keyword) {
				continue
			}
		}
		// 预约时间区间
		if (!tr.from.IsZero() || !tr.to.IsZero()) && it.GetAppointmentTime() != nil {
			t := it.GetAppointmentTime().AsTime()
			if !tr.from.IsZero() && t.Before(tr.from) {
				continue
			}
			if !tr.to.IsZero() && t.After(tr.to) {
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

// extractVerificationListFilter 解析核销记录列表过滤键（activityId/storeId/operatedBy）。
// 兼容前端传入 JSON 数字（float64）或字符串；命中即从剩余 query 剥离，避免残留 camelCase 键
// 下推至 go-crud 通用过滤（实体列名为 snake_case，不匹配会致 SQL 报错 500）。
func extractVerificationListFilter(req *paginationV1.PagingRequest) (*data.VerificationListFilter, *paginationV1.PagingRequest) {
	filter := &data.VerificationListFilter{}
	kv := parseQueryMap(req.GetQuery())
	if kv == nil {
		return filter, req
	}
	// activityId：场次过滤
	filter.ActivityId = takeUint32Query(kv, "activityId")
	// storeId：实际核销门店过滤（主办方视角）；店员视角由 ListRecords 强制覆盖为绑定门店
	filter.ActualVerifyStoreId = takeUint32Query(kv, "storeId")
	// operatedBy：核销店员过滤
	filter.OperatedBy = takeUint32Query(kv, "operatedBy")
	return filter, rebuildPagingRequest(req, kv)
}

// operatorIdFromCtx 从登录态取操作人 ID（防刷计数用；取失败返 0 不计数）
func operatorIdFromCtx(ctx context.Context) uint32 {
	op, err := auth.FromContext(ctx)
	if err != nil {
		return 0
	}
	return op.GetUserId()
}

// isMainOrganizer 判定主办方（ROLE-A 超级管理员：平台 admin 或 租户 admin；对应"主办方全量"角色）
func isMainOrganizer(op *authenticationV1.UserTokenPayload) bool {
	if op == nil {
		return false
	}
	return op.GetIsPlatformAdmin() || op.GetIsTenantAdmin()
}

// assertStoreInActivity 校验门店 ∈ 本活动协办门店集合（VER-R04/R24；主办方所选核销门店须是协办门店）
func (s *VerificationService) assertStoreInActivity(ctx context.Context, activityId, storeId uint32) error {
	storeIds, err := s.activityStoreRepo.ListStoreIDsByActivity(ctx, activityId)
	if err != nil {
		s.log.Errorf("查询活动协办门店失败 activityId=%d: %s", activityId, err.Error())
		return adminV1.ErrorInternalServerError("query activity stores failed")
	}
	for _, id := range storeIds {
		if id == storeId {
			return nil
		}
	}
	return adminV1.ErrorBadRequest("核销门店不在本活动协办门店中")
}

// parseUint32Safe 字符串安全转 uint32（失败返 0）
func parseUint32Safe(s string) uint32 {
	var n uint32
	_, _ = fmt.Sscanf(s, "%d", &n)
	return n
}

// lookupStoreName 从门店简要 map 取名称（降级空串）
func lookupStoreName(briefs map[uint32]*data.StoreBrief, storeId uint32) string {
	if briefs == nil {
		return ""
	}
	if b, ok := briefs[storeId]; ok && b != nil {
		return b.Name
	}
	return ""
}

// buildUserNameMap 用户集 → userId→展示名 map（优先 realname，回退 nickname）
func buildUserNameMap(users []*identityV1.User) map[uint32]string {
	m := make(map[uint32]string, len(users))
	for _, u := range users {
		if u == nil || u.Id == nil {
			continue
		}
		m[*u.Id] = firstNonEmpty(u.Realname, u.Nickname)
	}
	return m
}

// firstNonEmpty 取首个非空字符串指针值
func firstNonEmpty(ss ...*string) string {
	for _, s := range ss {
		if s != nil && *s != "" {
			return *s
		}
	}
	return ""
}

// collectActivityIds 从旅程列表收集去重的活动ID
func collectActivityIds(journeys []*folV1.SubjectJourney) []uint32 {
	seen := make(map[uint32]struct{})
	ids := make([]uint32, 0, len(journeys))
	for _, j := range journeys {
		id := j.GetActivityId()
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	return ids
}

// verResolveActivityNames 批量查活动名称（activity_id → name）
func (s *VerificationService) verResolveActivityNames(ctx context.Context, ids []uint32) map[uint32]string {
	m := make(map[uint32]string, len(ids))
	for _, id := range ids {
		act, err := s.activityRepo.GetEntity(ctx, id)
		if err != nil || act == nil {
			continue
		}
		if act.Name != nil {
			m[id] = *act.Name
		}
	}
	return m
}

// verifyCodeStatusToString proto 枚举转字符串（枚举值已去前缀，NONE/ACTIVE/INACTIVE/VERIFIED，对齐 ent 端命名）
func verifyCodeStatusToString(vcs folV1.VerifyCodeStatus) string {
	switch vcs {
	case folV1.VerifyCodeStatus_NONE:
		return "NONE"
	case folV1.VerifyCodeStatus_ACTIVE:
		return "ACTIVE"
	case folV1.VerifyCodeStatus_INACTIVE:
		return "INACTIVE"
	case folV1.VerifyCodeStatus_VERIFIED:
		return "VERIFIED"
	default:
		return "UNKNOWN"
	}
}

// ========== 核销反查（门店核销确认页：按核销码查受试者信息） ==========

// VerSubjectLookupResponse 核销反查响应（核销确认页消费）
type VerSubjectLookupResponse struct {
	SubjectID       uint32 `json:"subjectId"`
	SubjectRecordID uint32 `json:"subjectRecordId"`
	SubjectNo       string `json:"subjectNo"`
	Name            string `json:"name"`
	Age             uint32 `json:"age"`
	ActivityID      uint32 `json:"activityId"`
	ActivityName    string `json:"activityName"`
	JourneyStatus   string `json:"journeyStatus"`
}

// LookupSubjectByVerifyCode 按核销码反查受试者信息（门店核销确认页消费）。
// 聚合 FOL 旅程 + DAT 受试者 + ACT 活动名称。
func (s *VerificationService) LookupSubjectByVerifyCode(ctx context.Context, code string) (*VerSubjectLookupResponse, error) {
	// 1. 核销码格式校验
	if !verifyCodeRegex.MatchString(code) {
		return nil, adminV1.ErrorBadRequest("核销码格式非法")
	}
	// 2. 反查旅程
	journey, err := s.folService.GetJourneyByVerifyCode(ctx, code)
	if err != nil {
		return nil, adminV1.ErrorBadRequest("核销码无效或已失效")
	}
	subjectID := journey.GetSubjectId()
	if subjectID == 0 {
		return nil, adminV1.ErrorBadRequest("受试者信息不完整")
	}
	// 3. 查受试者详情
	subject, err := s.subjectRepo.GetByID(ctx, subjectID)
	if err != nil {
		s.log.Errorf("LookupSubject: GetByID(%d) failed: %v", subjectID, err)
		return nil, adminV1.ErrorNotFound("查询受试者失败")
	}
	// 4. 查活动名称
	var activityName string
	activityID := journey.GetActivityId()
	if activityID > 0 {
		if act, actErr := s.activityRepo.Get(ctx, activityID); actErr == nil && act != nil {
			activityName = act.GetName()
		}
	}
	var age uint32
	if subject.Age != nil {
		age = *subject.Age
	}
	return &VerSubjectLookupResponse{
		SubjectID:       subjectID,
		SubjectRecordID: journey.GetId(),
		SubjectNo:       subject.SubjectNo,
		Name:            subject.Name,
		Age:             age,
		ActivityID:      activityID,
		ActivityName:    activityName,
		JourneyStatus:   journey.GetJourneyStatus().String(),
	}, nil
}
