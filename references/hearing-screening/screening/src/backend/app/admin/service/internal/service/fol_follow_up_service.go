package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	kratosErrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/redis/go-redis/v9"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/emptypb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	folV1 "go-wind-admin/api/gen/go/fol/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/folsubjectjourney"
	entsubject "go-wind-admin/app/admin/service/internal/data/ent/subject"
	"go-wind-admin/pkg/middleware/auth"
)

// FollowUpService 回访预约管理服务（FOL 模块，PRD §7.1 接口 1~8 + 设计 §4.5 八上游写入契约）。
// 管理端核心动作（名单/详情/回访/改期/终止/重开/候选门店/核销码）+ 上游旅程状态推进 + identity 手机号消费。
// 跨模块数据（受试者签到/用户手机号/协办门店）经 repo 注入（对齐 ActivityService 注入 QuestionnaireRepo/userRepo 范式），
// 禁 FOL repo 层跨包 import identity/QUE/ACT ent。
type FollowUpService struct {
	adminV1.FollowUpServiceHTTPServer

	log *log.Helper

	journeyRepo          *data.FolSubjectJourneyRepo // 旅程状态宿主
	followUpRepo         *data.FolFollowUpRepo       // 回访留痕（append-only）
	subjectRepo          *data.SubjectRepo           // 受试者签到（subject_no/wechat_user_id）
	subjectAnswerRepo    *data.SubjectAnswerRepo     // QUE 答卷（问卷结论 conclusion，FOL-R24）
	userRepo             data.UserRepo               // identity 用户（手机号）
	activityStoreRepo    *data.ActivityStoreRepo     // ACT 协办门店候选
	folVerifyCodeService *FolVerifyCodeService       // 核销码生成 + 异步图片（FOL-R06/R07）
	folCouponService     *FolCouponService           // 优惠券发放 + 使用登记 + 聚合（FOL-06/M2）
	activityRepo         *data.ActivityRepo          // 活动名 enrichment（CV-03 发放记录 activityName JOIN）
	rdb                  *redis.Client               // 券核销防刷失败计数（CV-R33）
	storeUserService     *StoreUserService           // STO 绑定驱动可见性（CV-R22）
}

// NewFollowUpService 构造回访预约服务（构造函数豁免 ≤4 参数红线，对齐 ActivityService）。
func NewFollowUpService(
	ctx *bootstrap.Context,
	journeyRepo *data.FolSubjectJourneyRepo,
	followUpRepo *data.FolFollowUpRepo,
	subjectRepo *data.SubjectRepo,
	subjectAnswerRepo *data.SubjectAnswerRepo,
	userRepo data.UserRepo,
	activityStoreRepo *data.ActivityStoreRepo,
	folVerifyCodeService *FolVerifyCodeService,
	folCouponService *FolCouponService,
	activityRepo *data.ActivityRepo,
	rdb *redis.Client,
	storeUserService *StoreUserService,
) *FollowUpService {
	return &FollowUpService{
		log:                  ctx.NewLoggerHelper("service/fol"),
		journeyRepo:          journeyRepo,
		followUpRepo:         followUpRepo,
		subjectRepo:          subjectRepo,
		subjectAnswerRepo:    subjectAnswerRepo,
		userRepo:             userRepo,
		activityStoreRepo:    activityStoreRepo,
		folVerifyCodeService: folVerifyCodeService,
		folCouponService:     folCouponService,
		activityRepo:         activityRepo,
		rdb:                  rdb,
		storeUserService:     storeUserService,
	}
}

// ==================== 管理端接口（PRD §7.1）====================

// List 待回访名单（FOL-01，§5.1 FOL-R19~R23；手机号经 identity 批量补全，禁循环逐条）。
func (s *FollowUpService) List(ctx context.Context, req *paginationV1.PagingRequest) (*folV1.ListSubjectJourneyResponse, error) {
	// 接口入口日志（GLOBAL.md）
	s.log.Infof("【回访管理-名单】请求=%s", pagingLog(req))
	// 解析过滤条件（activityId/关键字/状态/进入时间区间/最近回访结果）
	filter, cleaned := s.extractFollowupListFilter(req)
	// 关键字（subject_no）预解析为 subject_id 集合（DB 级过滤保证分页正确）
	subjectIds, err := s.resolveKeywordSubjectIds(ctx, filter.Keyword)
	if err != nil {
		return nil, err
	}
	// 关键字有值但无命中 → 直接空集
	if filter.Keyword != "" && len(subjectIds) == 0 {
		return &folV1.ListSubjectJourneyResponse{Total: 0}, nil
	}
	// 旅程名单（仅存活；按 activity+status+subjectIds+时间+最近结果过滤分页）
	journeys, total, err := s.journeyRepo.List(ctx, cleaned, s.toJourneyListFilter(filter, subjectIds))
	if err != nil {
		return nil, err
	}
	// 批量 enrichment：subject_no + 手机号（一次性 IN，禁逐条）
	items, err := s.buildListItems(ctx, journeys)
	if err != nil {
		return nil, err
	}
	return &folV1.ListSubjectJourneyResponse{Items: items, Total: total}, nil
}

// Get 受试者详情（FOL-02，§5.2 FOL-R24；问卷结论暂降级为空，报告域接入后注入，R-FOL-04）。
func (s *FollowUpService) Get(ctx context.Context, req *folV1.GetSubjectJourneyRequest) (*folV1.SubjectJourneyDetail, error) {
	s.log.Infof("【回访管理-详情】请求=%d", req.GetSubjectRecordId())
	journey, err := s.journeyRepo.GetByID(ctx, req.GetSubjectRecordId())
	if err != nil {
		return nil, err
	}
	// 基本信息：subject_no + 手机号（脱敏）
	subjectNo, phone, err := s.resolveSubjectBrief(ctx, journey.SubjectID)
	if err != nil {
		return nil, err
	}
	// 预约门店名称（已预约时 appointed_store_id→sto_stores.name 富化，未预约返空）
	appointedStoreName, err := s.resolveAppointedStoreName(ctx, derefU32(journey.AppointedStoreID))
	if err != nil {
		return nil, err
	}
	// 问卷结论（QUE 答卷 levelCode/levelName/advice/nextRoute，FOL-R24；无答卷返 nil 不阻塞）
	conclusion, err := s.resolveConclusion(ctx, journey.SubjectID)
	if err != nil {
		return nil, err
	}
	// 回访历史（倒序，append-only）
	followUps, err := s.followUpRepo.ListBySubjectRecordId(ctx, journey.ID)
	if err != nil {
		return nil, err
	}
	// writable：非终态（VERIFIED/PURCHASED）且非瞬时 REPORT_GENERATED → 可回访操作
	writable := s.computeWritable(journey.JourneyStatus)
	return &folV1.SubjectJourneyDetail{
		Journey:            s.journeyRepo.ToDTO(journey),
		SubjectNo:          trans.Ptr(subjectNo),
		Phone:              trans.Ptr(maskPhone(phone)),
		AppointedStoreName: trans.Ptr(appointedStoreName),
		FollowUps:          followUps,
		Writable:           trans.Ptr(writable),
		Conclusion:         conclusion, // 问卷结论（QUE 答卷注入，FOL-R24；无答卷为 nil）
	}, nil
}

// Visit 执行回访（FOL-03/04/05，原子事务，设计 §4.1；条件更新 PENDING_FOLLOWUP→APPOINTED/ENDED）。
func (s *FollowUpService) Visit(ctx context.Context, req *folV1.VisitRequest) (*folV1.VisitResponse, error) {
	s.log.Infof("【回访管理-回访】请求=%s", visitReqLog(req))
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// ① 入口 + 状态校验（必须 PENDING_FOLLOWUP，FOL-R05）
	journey, err := s.assertPendingFollowup(ctx, req.GetSubjectRecordId(), req.GetVersion())
	if err != nil {
		return nil, err
	}
	// 分支：愿意到店 → 预约 + 核销码；不愿意 → 结束
	if req.GetWillingToVisit() == folV1.SubjectJourney_WILLING_VISIT {
		return s.visitWilling(ctx, req, journey, operator.UserId)
	}
	return s.visitUnwilling(ctx, req, journey, operator.UserId)
}

// visitWilling 愿意到店分支：预约字段校验 + 核销码生成 + 条件更新 PENDING→APPOINTED + 留痕。
func (s *FollowUpService) visitWilling(ctx context.Context, req *folV1.VisitRequest, journey *ent.FolSubjectJourney, operatorId uint32) (*folV1.VisitResponse, error) {
	// ③ 预约字段校验（store∈协办门店启用态、time、slot，FOL-R28/35）
	appt, err := s.validateAndParseAppointment(ctx, req, journey.ActivityID)
	if err != nil {
		return nil, err
	}
	// ④ 生成核销码（crypto/rand 8 位，冲突重试 ≤5，FOL-R07；委托核销码 service）
	code, err := s.folVerifyCodeService.GenerateCode(ctx)
	if err != nil {
		return nil, err
	}
	// ⑤⑥ 原子事务：条件更新 + INSERT 留痕（FOL-R37，任一失败回滚）
	params := &data.VisitAppointTxParams{
		Id: journey.ID, Version: journey.Version, OperatorId: operatorId,
		VerifyCode: code, StoreId: appt.storeId, AppointmentTime: appt.time, Slot: appt.slot,
	}
	if err := s.runVisitTx(ctx, params, s.buildWillingFollowUp(req, journey, operatorId)); err != nil {
		return nil, err
	}
	// ⑦ 核销码二维码图片异步生成（Asynq，事务后投递不阻塞；未就绪降级展示明文，FOL-R06）
	s.folVerifyCodeService.EnqueueImageGeneration(ctx, journey.ID, code)
	return &folV1.VisitResponse{
		VerifyCodeGenerated: trans.Ptr(true),
		JourneyStatus:       trans.Ptr(folV1.SubjectJourney_APPOINTED),
	}, nil
}

// visitUnwilling 不愿意到店分支：条件更新 PENDING→ENDED(REJECT_VISIT) + 留痕。
func (s *FollowUpService) visitUnwilling(ctx context.Context, req *folV1.VisitRequest, journey *ent.FolSubjectJourney, operatorId uint32) (*folV1.VisitResponse, error) {
	dto := s.buildUnwillingFollowUp(journey, operatorId)
	if err := s.runRejectTx(ctx, journey.ID, journey.Version, operatorId, dto); err != nil {
		return nil, err
	}
	return &folV1.VisitResponse{JourneyStatus: trans.Ptr(folV1.SubjectJourney_ENDED)}, nil
}

// runVisitTx 愿意到店事务：条件更新 PENDING→APPOINTED + 留痕（affected=0 → 状态非法 FOL-R05）。
func (s *FollowUpService) runVisitTx(ctx context.Context, p *data.VisitAppointTxParams, dto *folV1.FollowUp) error {
	return data.WithTx(ctx, s.journeyRepo.Client().Client(), func(tx *ent.Tx) error {
		// 条件更新（同时校验状态机 + 乐观锁）
		ok, err := s.journeyRepo.VisitAppointedInTx(ctx, tx, p)
		if err != nil {
			return err
		}
		if !ok {
			return adminV1.ErrorBadRequest("该受试者不在待回访状态或数据已被他人修改")
		}
		// INSERT 留痕（同事务）
		return s.followUpRepo.CreateInTx(ctx, tx, dto)
	})
}

// runRejectTx 不愿意到店事务：条件更新 PENDING→ENDED + 留痕。
func (s *FollowUpService) runRejectTx(ctx context.Context, id, version, operatorId uint32, dto *folV1.FollowUp) error {
	return data.WithTx(ctx, s.journeyRepo.Client().Client(), func(tx *ent.Tx) error {
		ok, err := s.journeyRepo.RejectVisitInTx(ctx, tx, id, version, operatorId)
		if err != nil {
			return err
		}
		if !ok {
			return adminV1.ErrorBadRequest("该受试者不在待回访状态或数据已被他人修改")
		}
		return s.followUpRepo.CreateInTx(ctx, tx, dto)
	})
}

// Reschedule 改期（FOL-R12；APPOINTED→APPOINTED 不改状态，核销码不变，version+1；门店∈协办校验 P2-3）。
func (s *FollowUpService) Reschedule(ctx context.Context, req *folV1.RescheduleRequest) (*emptypb.Empty, error) {
	s.log.Infof("【回访管理-改期】请求=%s", rescheduleReqLog(req))
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 前置：状态校验 + 门店∈协办门店 + mask 白名单
	journey, newAppt, err := s.prepareReschedule(ctx, req)
	if err != nil {
		return nil, err
	}
	// 事务：改期条件更新 + 留痕（含 previous_*）
	dto := s.buildRescheduleFollowUp(journey, newAppt, operator.UserId)
	if err := s.runRescheduleTx(ctx, journey, newAppt, operator.UserId, dto); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// prepareReschedule 改期前置：状态校验（仅已预约）+ 门店∈协办门店 + mask 白名单应用（FOL-R12/FOL-04）。
func (s *FollowUpService) prepareReschedule(ctx context.Context, req *folV1.RescheduleRequest) (*ent.FolSubjectJourney, parsedAppointment, error) {
	journey, err := s.assertAppointed(ctx, req.GetSubjectRecordId(), req.GetVersion())
	if err != nil {
		return nil, parsedAppointment{}, err
	}
	// mask 白名单应用（保留未改字段，FOL-R12）
	newAppt := s.applyRescheduleMask(req, journey)
	// 改期门店∈协办门店校验（FOL-04 约束，与预约一致；禁逐条）
	if err := s.assertStoreInActivity(ctx, journey.ActivityID, newAppt.storeId); err != nil {
		return nil, parsedAppointment{}, err
	}
	return journey, newAppt, nil
}

// runRescheduleTx 改期事务：条件更新预约字段（不改状态）+ 留痕（affected=0 → 仅已预约可改期）。
func (s *FollowUpService) runRescheduleTx(ctx context.Context, journey *ent.FolSubjectJourney, appt parsedAppointment, operatorId uint32, dto *folV1.FollowUp) error {
	p := &data.RescheduleTxParams{
		Id: journey.ID, Version: journey.Version, OperatorId: operatorId,
		StoreId: appt.storeId, AppointmentTime: appt.time, Slot: appt.slot,
	}
	return data.WithTx(ctx, s.journeyRepo.Client().Client(), func(tx *ent.Tx) error {
		ok, err := s.journeyRepo.RescheduleInTx(ctx, tx, p)
		if err != nil {
			return err
		}
		if !ok {
			return adminV1.ErrorBadRequest("仅已预约记录可改期")
		}
		return s.followUpRepo.CreateInTx(ctx, tx, dto)
	})
}

// Terminate 终止跟进（FOL-R14；APPOINTED→ENDED+TERMINATED，核销码失效）。
func (s *FollowUpService) Terminate(ctx context.Context, req *folV1.TerminateRequest) (*emptypb.Empty, error) {
	s.log.Infof("【回访管理-终止】请求=%s", terminateReqLog(req))
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	journey, err := s.assertAppointed(ctx, req.GetSubjectRecordId(), req.GetVersion())
	if err != nil {
		return nil, err
	}
	// OTHER 必填备注（FOL-R14）
	if req.GetTerminateReason() == folV1.FollowUp_OTHER && strings.TrimSpace(req.GetRemark()) == "" {
		return nil, adminV1.ErrorBadRequest("终止原因为其他时备注必填")
	}
	dto := s.buildTerminateFollowUp(req, journey, operator.UserId)
	if err := s.runTerminateTx(ctx, journey.ID, journey.Version, operator.UserId, dto); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// runTerminateTx 终止事务：条件更新 APPOINTED→ENDED(TERMINATED)+核销码失效 + 留痕。
func (s *FollowUpService) runTerminateTx(ctx context.Context, id, version, operatorId uint32, dto *folV1.FollowUp) error {
	return data.WithTx(ctx, s.journeyRepo.Client().Client(), func(tx *ent.Tx) error {
		ok, err := s.journeyRepo.TerminateInTx(ctx, tx, id, version, operatorId)
		if err != nil {
			return err
		}
		if !ok {
			return adminV1.ErrorBadRequest("仅已预约记录可终止")
		}
		return s.followUpRepo.CreateInTx(ctx, tx, dto)
	})
}

// Reopen 重新打开（FOL-R15；ENDED→PENDING_FOLLOWUP/APPOINTED，含改意愿 restoreTo）。
func (s *FollowUpService) Reopen(ctx context.Context, req *folV1.ReopenRequest) (*emptypb.Empty, error) {
	s.log.Infof("【回访管理-重开】请求=%s", reopenReqLog(req))
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	journey, err := s.assertReopenable(ctx, req.GetSubjectRecordId(), req.GetVersion())
	if err != nil {
		return nil, err
	}
	// 目标状态：前端显式 restoreTo 覆盖算法；否则倒序回溯定位（FOL-R15）
	restoreTo, err := s.resolveRestoreTo(ctx, journey, req.RestoreTo)
	if err != nil {
		return nil, err
	}
	dto := s.buildReopenFollowUp(req, journey, restoreTo, operator.UserId)
	if err := s.runReopenTx(ctx, journey.ID, journey.Version, operator.UserId, restoreTo, dto); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// runReopenTx 重开事务：条件更新 ENDED→target + 核销码按目标 + 留痕（FOL-R09）。
func (s *FollowUpService) runReopenTx(ctx context.Context, id, version, operatorId uint32, restoreTo folsubjectjourney.JourneyStatus, dto *folV1.FollowUp) error {
	p := &data.ReopenTxParams{Id: id, Version: version, OperatorId: operatorId, RestoreTo: restoreTo}
	return data.WithTx(ctx, s.journeyRepo.Client().Client(), func(tx *ent.Tx) error {
		ok, err := s.journeyRepo.ReopenInTx(ctx, tx, p)
		if err != nil {
			return err
		}
		if !ok {
			return adminV1.ErrorBadRequest("该记录不可由回访模块重新打开")
		}
		return s.followUpRepo.CreateInTx(ctx, tx, dto)
	})
}

// ListCandidateStores 协办门店候选（FOL-04；复用 ACT ListStoreIDsByActivity，禁 repo 跨包）。
func (s *FollowUpService) ListCandidateStores(ctx context.Context, req *folV1.ListCandidateStoresRequest) (*folV1.ListCandidateStoresResponse, error) {
	s.log.Infof("【回访管理-候选门店】请求=%d", req.GetActivityId())
	// 协办门店 ID 集合（ACT）
	storeIds, err := s.activityStoreRepo.ListStoreIDsByActivity(ctx, req.GetActivityId())
	if err != nil {
		return nil, err
	}
	// 批量取门店简要（含地址/电话，一次性 IN）
	briefs, err := s.activityStoreRepo.GetStoreBriefsByIDs(ctx, storeIds)
	if err != nil {
		return nil, err
	}
	// 组装候选列表
	items := make([]*folV1.CandidateStore, 0, len(briefs))
	for _, sid := range storeIds {
		if b := briefs[sid]; b != nil {
			items = append(items, &folV1.CandidateStore{
				Id: trans.Ptr(b.ID), Name: trans.Ptr(b.Name), Code: trans.Ptr(b.Code),
				Address: trans.Ptr(b.Address), Phone: trans.Ptr(b.Phone),
			})
		}
	}
	return &folV1.ListCandidateStoresResponse{Items: items}, nil
}

// GetVerifyCode 核销码查看（FOL-R06/R09；分状态响应，NONE/VERIFIED 不返明文）。
func (s *FollowUpService) GetVerifyCode(ctx context.Context, req *folV1.GetVerifyCodeRequest) (*folV1.VerifyCode, error) {
	s.log.Infof("【回访管理-核销码】请求=%d", req.GetSubjectRecordId())
	journey, err := s.journeyRepo.GetByID(ctx, req.GetSubjectRecordId())
	if err != nil {
		return nil, err
	}
	// 状态映射 proto VerifyCodeStatus（ent→proto）
	status := mapVerifyCodeStatusToProto(journey.VerifyCodeStatus)
	resp := &folV1.VerifyCode{
		SubjectRecordId:  trans.Ptr(journey.ID),
		VerifyCodeStatus: trans.Ptr(status),
		VerifyQrImageUrl: journey.VerifyQrImageURL,
	}
	// NONE/VERIFIED 不返明文（FOL-R06）；ACTIVE/INACTIVE 返明文
	if journey.VerifyCodeStatus == folsubjectjourney.VerifyCodeStatusActive || journey.VerifyCodeStatus == folsubjectjourney.VerifyCodeStatusInactive {
		resp.VerifyCode = journey.VerifyCode
	}
	// regenerateImage=true 重新触发二维码图片异步生成（仅已有核销码时，FOL-R06）
	if req.GetRegenerateImage() && journey.VerifyCode != nil && *journey.VerifyCode != "" {
		s.folVerifyCodeService.EnqueueImageGeneration(ctx, journey.ID, *journey.VerifyCode)
	}
	return resp, nil
}

// ==================== 优惠券发放（FOL-06/M2，薄委托 FolCouponService）====================

// IssueCoupon 优惠券发放（FOL-06；行锁方案① + 有效期固化 + 上限/重复/终态校验）。
func (s *FollowUpService) IssueCoupon(ctx context.Context, req *folV1.IssueCouponRequest) (*folV1.CouponIssue, error) {
	return s.folCouponService.IssueCoupon(ctx, req)
}

// ListIssuedCoupons 已发放券列表（FOL-06；某受试者已发放券，券快照+状态+有效期）。
func (s *FollowUpService) ListIssuedCoupons(ctx context.Context, req *folV1.ListIssuedCouponsRequest) (*folV1.ListIssuedCouponsResponse, error) {
	return s.folCouponService.ListIssuedCoupons(ctx, req)
}

// ListIssuableCoupons 活动候选券（FOL-06；本活动券配置 + 已发放/上限聚合）。
func (s *FollowUpService) ListIssuableCoupons(ctx context.Context, req *folV1.ListIssuableCouponsRequest) (*folV1.ListIssuableCouponsResponse, error) {
	return s.folCouponService.ListIssuableCoupons(ctx, req)
}

// RegisterCouponUse 券使用登记（内部 VER-03 调；ISSUED→USED 幂等，FOL-R42）。
func (s *FollowUpService) RegisterCouponUse(ctx context.Context, req *folV1.RegisterCouponUseRequest) (*emptypb.Empty, error) {
	return s.folCouponService.RegisterCouponUse(ctx, req)
}

// UseCouponByCode 券核销（CV-02，门店端 C-store；委托 folCouponService + JOIN subject_no 组装响应）。
func (s *FollowUpService) UseCouponByCode(ctx context.Context, req *folV1.UseCouponByCodeRequest) (*folV1.UseCouponByCodeResponse, error) {
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 防刷预检（CV-R33；Redis 故障降级放行，不阻断核销）
	if s.isCouponVerifyLocked(ctx, operator.UserId) {
		return nil, adminV1.ErrorBadRequest("核销失败次数过多，请稍后再试")
	}
	// 核销核心（反查→CV-R04校验→registerUseCore）
	issue, alreadyUsed, err := s.folCouponService.UseCouponByCode(ctx, req.GetCouponCode(), operator.UserId)
	if err != nil {
		// 防刷（CV-R33）：仅"券码无效/状态非法"计入；"券已过期"不计（受试者券过期是正常场景，非店员过错）
		if !isCouponExpiredErr(err) {
			s.incrCouponVerifyFail(ctx, operator.UserId)
		}
		return nil, err
	}
	// 成功/幂等命中不计失败
	return s.buildCouponVerifyResponse(ctx, issue, alreadyUsed), nil
}

// GetCouponByCode 券码反查（CV-R16，只读预览；委托 folCouponService + JOIN subject_no）。
func (s *FollowUpService) GetCouponByCode(ctx context.Context, req *folV1.GetCouponByCodeRequest) (*folV1.CouponPreview, error) {
	issue, err := s.folCouponService.GetCouponByCode(ctx, req.GetCouponCode())
	if err != nil {
		return nil, err
	}
	return s.buildCouponPreview(ctx, issue), nil
}

// ListCouponIssues 优惠券发放记录列表（CV-03）。
// 本期 MVP：全量分页；activityId/status/subjectNo 过滤 + 绑定驱动可见性 + activity_name/issued_by_name JOIN 待增强（CV-R21/R22）。
func (s *FollowUpService) ListCouponIssues(ctx context.Context, req *paginationV1.PagingRequest) (*folV1.ListCouponIssuesResponse, error) {
	// 解析过滤：activityId + status + keyword（subject_no）
	activityId := extractActivityId(req)
	statusStr, keyword := "", ""
	if kv := parseQueryMap(req.GetQuery()); kv != nil {
		if v, ok := kv["status"].(string); ok {
			statusStr = v
		}
		if v, ok := kv["keyword"].(string); ok {
			keyword = v
		}
	}
	page := int(req.GetPage())
	pageSize := int(req.GetPageSize())
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	// 受试记录过滤集合（可见性 CV-R22 + subjectNo；nil=全量）
	recordIds, err := s.resolveCouponIssueRecordIds(ctx, keyword)
	if err != nil {
		return nil, err
	}
	// 非 nil 且空 → 无匹配（返空，区别于 nil=全量）
	if recordIds != nil && len(recordIds) == 0 {
		return &folV1.ListCouponIssuesResponse{Total: 0}, nil
	}
	items, total, err := s.folCouponService.ListCouponIssues(ctx, activityId, statusStr, recordIds, page, pageSize)
	if err != nil {
		return nil, err
	}
	return s.buildCouponIssueRecords(ctx, items, total), nil
}

// resolveCouponIssueRecordIds 解析受试记录过滤集合（可见性 CV-R22 + subjectNo 关键字；nil=全量）。
// 有绑定门店→按 appointed_store_id 收敛；keyword→subject_no→recordIds；两者取交集；均无→nil。
func (s *FollowUpService) resolveCouponIssueRecordIds(ctx context.Context, keyword string) ([]uint32, error) {
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// ① 可见性：绑定驱动（有绑定→本店 journey recordIds）
	storeIds, hasStore, err := s.resolveStoreRecordIds(ctx, operator.UserId)
	if err != nil {
		return nil, err
	}
	// 无 keyword 且无可见性 → 全量（nil）
	if keyword == "" && !hasStore {
		return nil, nil
	}
	// ② keyword：subject_no → recordIds
	var kwIds []uint32
	hasKw := keyword != ""
	if hasKw {
		kwIds = s.resolveRecordIdsBySubjectNoSafe(ctx, keyword)
	}
	return mergeCouponRecordIds(storeIds, hasStore, kwIds, hasKw), nil
}

// resolveStoreRecordIds 绑定驱动可见性 recordIds（有绑定→本店 journey；无绑定→不收敛）。
func (s *FollowUpService) resolveStoreRecordIds(ctx context.Context, userId uint32) ([]uint32, bool, error) {
	storeId, found, _ := s.storeUserService.GetUserActiveStoreId(ctx, userId)
	if !found || storeId == 0 {
		return nil, false, nil // 无绑定→全量
	}
	ids, err := s.journeyRepo.ListIDsByAppointedStore(ctx, storeId)
	return ids, true, err
}

// resolveRecordIdsBySubjectNoSafe 按受试者编号关键字反查 recordIds（失败/无匹配返空 slice，不抛错）。
func (s *FollowUpService) resolveRecordIdsBySubjectNoSafe(ctx context.Context, keyword string) []uint32 {
	subjectIds, err := s.subjectRepo.ListIDsBySubjectNoLike(ctx, keyword)
	if err != nil || len(subjectIds) == 0 {
		return []uint32{}
	}
	journeys, err := s.journeyRepo.ListBySubjectIds(ctx, subjectIds)
	if err != nil {
		return []uint32{}
	}
	ids := make([]uint32, 0, len(journeys))
	for _, j := range journeys {
		ids = append(ids, j.ID)
	}
	return ids
}

// mergeCouponRecordIds 合并可见性/keyword recordIds（两者取交集；单一用该集合）。
func mergeCouponRecordIds(storeIds []uint32, hasStore bool, kwIds []uint32, hasKw bool) []uint32 {
	switch {
	case hasStore && hasKw:
		return intersectUint32(storeIds, kwIds)
	case hasStore:
		return storeIds
	default:
		return kwIds
	}
}

// intersectUint32 两个 uint32 切片取交集（合并可见性/关键字过滤集合）。
func intersectUint32(a, b []uint32) []uint32 {
	set := make(map[uint32]struct{}, len(a))
	for _, x := range a {
		set[x] = struct{}{}
	}
	out := make([]uint32, 0)
	for _, x := range b {
		if _, ok := set[x]; ok {
			out = append(out, x)
		}
	}
	return out
}

// resolveSubjectNoByRecord 按受试记录 ID 解析受试者编号（journey.subject_id → dat_subjects.subject_no；查不到返空不阻塞）。
func (s *FollowUpService) resolveSubjectNoByRecord(ctx context.Context, recordId uint32) string {
	if recordId == 0 {
		return ""
	}
	// journey → subject_id
	journey, err := s.journeyRepo.GetByID(ctx, recordId)
	if err != nil || journey == nil {
		return ""
	}
	// subject_id → subject_no（复用 resolveSubjectBrief）
	subjectNo, _, err := s.resolveSubjectBrief(ctx, journey.SubjectID)
	if err != nil {
		return ""
	}
	return subjectNo
}

// buildCouponVerifyResponse 组装券核销响应（CV-R17；含 subject_no JOIN，幂等 alreadyUsed 区分本次成功/已被核销）。
func (s *FollowUpService) buildCouponVerifyResponse(ctx context.Context, issue *folV1.CouponIssue, alreadyUsed bool) *folV1.UseCouponByCodeResponse {
	return &folV1.UseCouponByCodeResponse{
		CouponName:  issue.CouponName,
		Status:      issue.Status,
		UsedAt:      issue.UsedAt,
		AlreadyUsed: trans.Ptr(alreadyUsed),
		SubjectNo:   trans.Ptr(s.resolveSubjectNoByRecord(ctx, issue.GetSubjectRecordId())),
	}
}

// buildCouponPreview 组装券反查预览（CV-R16；含 subject_no JOIN，不下发内部 id）。
func (s *FollowUpService) buildCouponPreview(ctx context.Context, issue *folV1.CouponIssue) *folV1.CouponPreview {
	return &folV1.CouponPreview{
		CouponName:  issue.CouponName,
		BenefitDesc: issue.BenefitDesc,
		Status:      issue.Status,
		ValidUntil:  issue.ValidUntil,
		SubjectNo:   trans.Ptr(s.resolveSubjectNoByRecord(ctx, issue.GetSubjectRecordId())),
	}
}

// buildCouponIssueRecords 组装发放记录列表（CV-03；JOIN subject_no/activity_name/issued_by_name）。
// activity_name/issued_by_name 批量解析；subject_no 单条解析（单页 ≤20 可接受）；不下发券码明文（CV-R23）。
func (s *FollowUpService) buildCouponIssueRecords(ctx context.Context, items []*folV1.CouponIssue, total int) *folV1.ListCouponIssuesResponse {
	if len(items) == 0 {
		return &folV1.ListCouponIssuesResponse{Total: uint64(total)}
	}
	activityNameMap := s.resolveActivityNamesByCoupons(ctx, items)
	issuedByMap := s.resolveUserNamesByCoupons(ctx, items)
	records := make([]*folV1.CouponIssueRecord, 0, len(items))
	for _, it := range items {
		records = append(records, &folV1.CouponIssueRecord{
			Id:           it.Id,
			ActivityId:   it.ActivityId,
			ActivityName: trans.Ptr(activityNameMap[it.GetActivityId()]),
			CouponName:   it.CouponName,
			BenefitDesc:  it.BenefitDesc,
			ValidFrom:    it.ValidFrom,
			ValidUntil:   it.ValidUntil,
			Status:       it.Status,
			IssuedAt:     it.IssuedAt,
			UsedAt:       it.UsedAt,
			IssuedBy:     it.IssuedBy,
			IssuedByName: trans.Ptr(issuedByMap[it.GetIssuedBy()]),
			SubjectNo:    trans.Ptr(s.resolveSubjectNoByRecord(ctx, it.GetSubjectRecordId())),
		})
	}
	return &folV1.ListCouponIssuesResponse{Items: records, Total: uint64(total)}
}

// resolveActivityNamesByCoupons 批量解析活动名（去重 + 循环 GetEntity，复用 VER verResolveActivityNames 范式）。
func (s *FollowUpService) resolveActivityNamesByCoupons(ctx context.Context, items []*folV1.CouponIssue) map[uint32]string {
	m := make(map[uint32]string, len(items))
	for _, it := range items {
		id := it.GetActivityId()
		if _, ok := m[id]; ok {
			continue // 已解析，跳过
		}
		act, err := s.activityRepo.GetEntity(ctx, id)
		if err != nil || act == nil || act.Name == nil {
			continue
		}
		m[id] = *act.Name
	}
	return m
}

// resolveUserNamesByCoupons 批量解析发放人昵称（去重 + userRepo.ListUsersByIds 批量，禁逐条查库）。
func (s *FollowUpService) resolveUserNamesByCoupons(ctx context.Context, items []*folV1.CouponIssue) map[uint32]string {
	m := make(map[uint32]string, len(items))
	idSet := make(map[uint32]struct{}, len(items))
	for _, it := range items {
		idSet[it.GetIssuedBy()] = struct{}{}
	}
	ids := make([]uint32, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return m
	}
	users, err := s.userRepo.ListUsersByIds(ctx, ids)
	if err != nil {
		s.log.Errorf("批量查发放人失败: %s", err.Error())
		return m
	}
	for _, u := range users {
		m[u.GetId()] = u.GetNickname()
	}
	return m
}

// isCouponVerifyLocked 券核销防刷锁定预检（CV-R33；Redis 故障降级放行，不阻断核销）。
func (s *FollowUpService) isCouponVerifyLocked(ctx context.Context, userId uint32) bool {
	if s.rdb == nil {
		return false
	}
	v, err := s.rdb.Get(ctx, couponVerifyLockKey(userId)).Result()
	if err != nil {
		return false // Redis 故障/未命中 → 降级放行
	}
	return v != ""
}

// incrCouponVerifyFail 券核销失败计数（INCR 原子 + 首次 TTL + 达阈值锁定；复用 verFailThreshold/verLockMinutes 常量）。
func (s *FollowUpService) incrCouponVerifyFail(ctx context.Context, userId uint32) {
	if s.rdb == nil || userId == 0 {
		return
	}
	key := couponVerifyFailKey(userId)
	n, err := s.rdb.Incr(ctx, key).Result()
	if err != nil {
		s.log.Errorf("券核销防刷计数 Redis 故障 userId=%d: %s", userId, err.Error())
		return
	}
	if n == 1 {
		_ = s.rdb.Expire(ctx, key, verLockMinutes*time.Minute).Err()
	}
	if n >= verFailThreshold {
		_ = s.rdb.Set(ctx, couponVerifyLockKey(userId), "1", verLockMinutes*time.Minute).Err()
	}
}

// couponVerifyFailKey/couponVerifyLockKey 券核销防刷 key（独立前缀 coupon:verify:*，与 VER ver:verify:* 区分）。
func couponVerifyFailKey(uid uint32) string { return fmt.Sprintf("coupon:verify:fail:%d", uid) }
func couponVerifyLockKey(uid uint32) string { return fmt.Sprintf("coupon:verify:lock:%d", uid) }

// isCouponExpiredErr 判断是否"券已过期"业务错误（CV-R33：EXPIRED 不计入防刷失败）。
// 按 kratos Error message 判定（本项目文案统一，可控）。
func isCouponExpiredErr(err error) bool {
	var ke *kratosErrors.Error
	if errors.As(err, &ke) {
		return ke.Message == "券已过期"
	}
	return false
}


// ==================== 八上游写入契约（设计 §4.5，禁 repo 跨包）====================

// EnsureSubjectRecordCreated 签到时创建旅程（1:1，幂等；survey CheckIn 调用，task 0007）。
func (s *FollowUpService) EnsureSubjectRecordCreated(ctx context.Context, subjectId, activityId, tenantId uint32) error {
	// 幂等：已存在直接返回
	exist, err := s.journeyRepo.GetBySubjectId(ctx, subjectId)
	if err != nil {
		return err
	}
	if exist != nil {
		return nil
	}
	// 操作人（survey 请求 ctx 携带 JWT）
	operatorId := operatorUserId(ctx)
	// 创建（1:1；唯一冲突=并发创建，幂等忽略）
	_, err = s.journeyRepo.CreateForCheckIn(ctx, subjectId, activityId, tenantId, operatorId)
	if ent.IsConstraintError(err) {
		return nil
	}
	return err
}

// AdvanceJourney 上游状态推进（QUE/DAT/REPORT；service 层契约，设计 §4.5）。
func (s *FollowUpService) AdvanceJourney(ctx context.Context, subjectRecordId uint32, from, to folsubjectjourney.JourneyStatus) error {
	// 取当前版本（上游调用方不感知 version，service 内补）
	journey, err := s.journeyRepo.GetByID(ctx, subjectRecordId)
	if err != nil {
		return err
	}
	ok, err := s.journeyRepo.AdvanceJourney(ctx, subjectRecordId, &data.JourneyStatusTransition{From: from, To: to, Version: journey.Version})
	if err != nil {
		return err
	}
	if !ok {
		// 状态机守卫失败（上游推进非法/已变更），幂等语义：当前已是 to 态则视为成功
		if journey.JourneyStatus == to {
			return nil
		}
		return adminV1.ErrorBadRequest("状态推进非法或已变更")
	}
	return nil
}

// DispatchOutcome SM-09 分流结果（报告域"报告分流"审计区分用，RPT PRD RPT-R53）。
type DispatchOutcome string

const (
	// DispatchedPendingFollowup 已分流至待回访
	DispatchedPendingFollowup DispatchOutcome = "PENDING_FOLLOWUP"
	// DispatchedEnded 已分流至已结束（不接受回访）
	DispatchedEnded DispatchOutcome = "ENDED"
	// DispatchNoop 旅程已 ≥ 待回访，幂等空操作（不回退不覆盖，RPT-R52）
	DispatchNoop DispatchOutcome = "NOOP"
)

// TriggerPostReportDispatch 报告生成后 SM-09 分流（报告域回调，RPT PRD RD-11/RD-14，设计 §3.8.3）。
// 按 subject_id（=sys_dat_subjects.id）定位旅程行（缺行补建）；PENDING_FOLLOWUP 之前任意态追赶分流；已分流幂等 no-op。
// acceptFollowup 归一由调用方完成（true/NULL→true 进待回访；false→已结束+NOT_ACCEPT_FOLLOWUP，RD-12）。
func (s *FollowUpService) TriggerPostReportDispatch(ctx context.Context, subjectId uint32, acceptFollowup bool) (DispatchOutcome, error) {
	// 定位/补建旅程行（1:1 按签到记录）
	journey, err := s.ensureJourneyForDispatch(ctx, subjectId)
	if err != nil {
		return "", err
	}
	// 追赶语义条件更新（状态机 + 乐观锁双守卫）
	ok, err := s.journeyRepo.DispatchPostReport(ctx, journey.ID, journey.Version, acceptFollowup)
	if err != nil {
		return "", err
	}
	// 命中：按分支返回分流结果
	if ok {
		if acceptFollowup {
			return DispatchedPendingFollowup, nil
		}
		return DispatchedEnded, nil
	}
	// 未命中：重读归因（no-op 或并发冲突）
	return s.classifyDispatchMiss(ctx, journey.ID)
}

// ensureJourneyForDispatch 分流前定位旅程行（1:1；缺行走补建路径）。
func (s *FollowUpService) ensureJourneyForDispatch(ctx context.Context, subjectId uint32) (*ent.FolSubjectJourney, error) {
	journey, err := s.journeyRepo.GetBySubjectId(ctx, subjectId)
	if err != nil {
		return nil, err
	}
	// 已有旅程行直接返回
	if journey != nil {
		return journey, nil
	}
	return s.createJourneyForDispatch(ctx, subjectId)
}

// createJourneyForDispatch 缺行补建（非签到路径：门店临时绑定/医生端绑定；复用 CreateForCheckIn 幂等语义，RD-14）。
func (s *FollowUpService) createJourneyForDispatch(ctx context.Context, subjectId uint32) (*ent.FolSubjectJourney, error) {
	subjects, err := s.subjectRepo.ListByIDs(ctx, []uint32{subjectId})
	if err != nil {
		return nil, err
	}
	// 受试记录缺失（异常数据）：无法补建
	if len(subjects) == 0 {
		return nil, adminV1.ErrorBadRequest("受试记录不存在，无法分流")
	}
	subj := subjects[0]
	// 活动缺失属脏数据边界：activity_id=0 落行（名单按活动过滤不可见），仅告警不阻断
	if subj.ActivityID == nil {
		s.log.Warnf("分流补建旅程缺活动ID subjectId=%d（activity_id=0 落行）", subjectId)
	}
	row, err := s.journeyRepo.CreateForCheckIn(ctx, subjectId, derefU32(subj.ActivityID), derefU32(subj.TenantID), 0)
	// 唯一冲突=并发已建（如同时签到），幂等重读
	if ent.IsConstraintError(err) {
		return s.requireJourneyBySubject(ctx, subjectId)
	}
	return row, err
}

// requireJourneyBySubject 重读旅程行，仍缺失按业务异常返回（防 nil 解引用；软删占位等脏数据拦截）。
func (s *FollowUpService) requireJourneyBySubject(ctx context.Context, subjectId uint32) (*ent.FolSubjectJourney, error) {
	journey, err := s.journeyRepo.GetBySubjectId(ctx, subjectId)
	if err != nil {
		return nil, err
	}
	if journey == nil {
		return nil, adminV1.ErrorBadRequest("旅程记录异常，无法分流")
	}
	return journey, nil
}

// classifyDispatchMiss 分流条件更新未命中的归因：已 ≥ 待回访 → 幂等 no-op；否则并发漂移报错（调用方兜底重触发）。
func (s *FollowUpService) classifyDispatchMiss(ctx context.Context, journeyId uint32) (DispatchOutcome, error) {
	journey, err := s.journeyRepo.GetByID(ctx, journeyId)
	if err != nil {
		return "", err
	}
	// 已进入待回访及之后（含已结束）：不回退不覆盖（RPT-R52）
	if isPostDispatchState(journey.JourneyStatus) {
		return DispatchNoop, nil
	}
	return "", adminV1.ErrorBadRequest("分流状态并发冲突，请重试")
}

// ==================== 展示聚合读契约（RPT-R55/DR-13，计划 055937）====================

// folToDatJourneyMap FOL→DAT 旅程枚举映射（分流后五态，RPT PRD §4.3 对照表**唯一实现点**；消费方禁自行映射）。
var folToDatJourneyMap = map[folsubjectjourney.JourneyStatus]entsubject.JourneyStatus{
	folsubjectjourney.JourneyStatusPendingFollowup: entsubject.JourneyStatusPendingFollowUp,
	folsubjectjourney.JourneyStatusAppointed:       entsubject.JourneyStatusReserved,
	folsubjectjourney.JourneyStatusVerified:        entsubject.JourneyStatusVerified,
	folsubjectjourney.JourneyStatusPurchased:       entsubject.JourneyStatusPurchased,
	folsubjectjourney.JourneyStatusEnded:           entsubject.JourneyStatusClosed,
}

// MapAggregatedJourneyBySubjectIds 批量聚合读：签到记录ID → 分流后旅程状态（DAT 枚举域）。
// 仅返回已分流（rank>REPORT_GENERATED）的行，未分流不入 map——消费方命中覆盖、未命中沿用 DAT 表（RPT-R55）。
func (s *FollowUpService) MapAggregatedJourneyBySubjectIds(ctx context.Context, subjectIds []uint32) (map[uint32]entsubject.JourneyStatus, error) {
	out := make(map[uint32]entsubject.JourneyStatus, len(subjectIds))
	// 空集短路
	if len(subjectIds) == 0 {
		return out, nil
	}
	// 一次 IN 批量取旅程（禁 N+1）
	journeys, err := s.journeyRepo.ListBySubjectIds(ctx, subjectIds)
	if err != nil {
		return nil, err
	}
	// 仅收已分流行（映射表未命中即前置态，跳过）
	for _, j := range journeys {
		if st, ok := folToDatJourneyMap[j.JourneyStatus]; ok {
			out[j.SubjectID] = st
		}
	}
	return out, nil
}

// isPostDispatchState 旅程是否已处于分流后状态（PENDING_FOLLOWUP 及之后 + ENDED）。
func isPostDispatchState(st folsubjectjourney.JourneyStatus) bool {
	switch st {
	case folsubjectjourney.JourneyStatusPendingFollowup,
		folsubjectjourney.JourneyStatusAppointed,
		folsubjectjourney.JourneyStatusVerified,
		folsubjectjourney.JourneyStatusPurchased,
		folsubjectjourney.JourneyStatusEnded:
		return true
	}
	return false
}

// AutoEndStale 系统每日任务滞留清理（SM-07；→ENDED+AUTO_ENDED/NO_PURCHASE，设计 §4.5）。
func (s *FollowUpService) AutoEndStale(ctx context.Context, subjectRecordId uint32, reason folsubjectjourney.EndReason) error {
	return s.autoEnd(ctx, subjectRecordId, reason)
}

// MarkVerified VER-02 核销成功（APPOINTED→VERIFIED + 核销码终态；VER 未落地占位，设计 §4.5）。
func (s *FollowUpService) MarkVerified(ctx context.Context, subjectRecordId uint32) error {
	return s.AdvanceJourney(ctx, subjectRecordId, folsubjectjourney.JourneyStatusAppointed, folsubjectjourney.JourneyStatusVerified)
}

// MarkPurchased VER-03 购机确认（VERIFIED→PURCHASED；VER 未落地占位，设计 §4.5）。
func (s *FollowUpService) MarkPurchased(ctx context.Context, subjectRecordId uint32) error {
	return s.AdvanceJourney(ctx, subjectRecordId, folsubjectjourney.JourneyStatusVerified, folsubjectjourney.JourneyStatusPurchased)
}

// ==================== VER 下游契约（VER-01/02 消费，设计 §4.5/§7.2；禁 VER repo 跨包，经本 service 暴露）====================

// GetJourneyByVerifyCode VER-02 核销反查（按核销码查受试记录；返回 DTO，VER 读 id/appointedStoreId/journeyStatus/verifyCodeStatus/version）。
func (s *FollowUpService) GetJourneyByVerifyCode(ctx context.Context, code string) (*folV1.SubjectJourney, error) {
	row, err := s.journeyRepo.GetByVerifyCode(ctx, code)
	if err != nil {
		return nil, err
	}
	return s.journeyRepo.ToDTO(row), nil
}

// ListAppointedByActivityStore VER-01 待核销名单（storeId>0 按门店收敛·店员视角；storeId==0 全量·无绑定/主办方视角，绑定驱动可见性 VER-R12）。
// 返回旅程 DTO 集；subject_no/手机号 enrichment 由 VER 经 identity/subject 注入（或后续按需补 enrichment 方法）。
func (s *FollowUpService) ListAppointedByActivityStore(ctx context.Context, activityId, storeId uint32) ([]*folV1.SubjectJourney, error) {
	rows, err := s.journeyRepo.ListAppointedByActivityStore(ctx, activityId, storeId)
	if err != nil {
		return nil, err
	}
	return s.journeyRepo.ToDTOs(rows), nil
}

// MapSubjectIdByRecordIds 批量：受试记录ID（旅程主键）→ subject_id（VER 核销记录富化受试者ID；一次性 IN 禁逐条查询）。
// 未命中的 recordId 不出现在返回 map 中（调用方按 ok 判定，缺失即 subjectId=0）。
func (s *FollowUpService) MapSubjectIdByRecordIds(ctx context.Context, recordIds []uint32) (map[uint32]uint32, error) {
	out := make(map[uint32]uint32, len(recordIds))
	// 空集短路
	if len(recordIds) == 0 {
		return out, nil
	}
	rows, err := s.journeyRepo.ListByIDs(ctx, recordIds)
	if err != nil {
		return out, err
	}
	// 旅程主键 id 即受试记录ID，映射到受试者主键 subject_id
	for _, j := range rows {
		out[j.ID] = j.SubjectID
	}
	return out, nil
}

// MarkVerifiedInTx VER-02 核销状态推进（事务内条件更新 APPOINTED→VERIFIED + verifyCodeStatus→VERIFIED + version+1）。
// VER 在其核销事务内调用（共享 *ent.Tx，Q-VER-03）。返回 affected：true=本次核销成功（写 VERIFICATION）；false=已被他人核销（幂等 alreadyVerified=true，不写留痕）。
func (s *FollowUpService) MarkVerifiedInTx(ctx context.Context, tx *ent.Tx, subjectRecordId, version, operatorId uint32) (bool, error) {
	return s.journeyRepo.MarkVerifiedInTx(ctx, tx, subjectRecordId, version, operatorId)
}

// autoEnd 条件结束旅程（上游/系统任务复用；下沉 repo.EndWithReason 封装 ent 写入，保持三层分层）。
func (s *FollowUpService) autoEnd(ctx context.Context, subjectRecordId uint32, reason folsubjectjourney.EndReason) error {
	journey, err := s.journeyRepo.GetByID(ctx, subjectRecordId)
	if err != nil {
		return err
	}
	// 已结束幂等
	if journey.JourneyStatus == folsubjectjourney.JourneyStatusEnded {
		return nil
	}
	// 条件更新 → ENDED + end_reason（同时校验状态机 from + 乐观锁 version，单次条件更新）
	ok, err := s.journeyRepo.EndWithReason(ctx, subjectRecordId, journey.Version, journey.JourneyStatus, reason)
	if err != nil {
		return err
	}
	if !ok {
		return adminV1.ErrorBadRequest("状态已变更，无法结束")
	}
	return nil
}
