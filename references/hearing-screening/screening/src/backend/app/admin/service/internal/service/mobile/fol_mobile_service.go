package mobile

import (
	"context"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/timestamppb"

	mobileV1 "go-wind-admin/api/gen/go/mobile/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/folsubjectjourney"
	"go-wind-admin/pkg/middleware/auth"
)

// FolMobileService C 端回访结果下发服务（FOL PRD §7.3；受试者小程序端，JWT 鉴权）。
// M1：GetMyVerifyCode（核销码分态响应）；M2：GetMyAppointment（预约门店信息）+ GetMyCoupons（优惠券列表）。
// 受试者身份经 auth.FromContext（wechat_user_id → subjects → journeys），禁绕过鉴权。
type FolMobileService struct {
	mobileV1.FollowUpHTTPServer

	log             *log.Helper
	subjectRepo     *data.SubjectRepo             // wechat_user_id → subject_ids
	journeyRepo     *data.FolSubjectJourneyRepo   // subject_ids → journeys（核销码/状态）
	couponRepo      *data.FolCouponIssueRepo      // 已发放券（GetMyCoupons，M2）
	storeRepo       *data.StoreRepo               // 门店信息（GetMyAppointment，M2）
	folCouponService interface{ EnqueueCouponImage(ctx context.Context, couponIssueId uint32, verifyCode string) } // 券二维码重新生成（CV-05 降级兜底）
}

// NewFolMobileService 构造 C 端回访下发服务。
func NewFolMobileService(
	ctx *bootstrap.Context,
	subjectRepo *data.SubjectRepo,
	journeyRepo *data.FolSubjectJourneyRepo,
	couponRepo *data.FolCouponIssueRepo,
	storeRepo *data.StoreRepo,
	folCouponService interface{ EnqueueCouponImage(ctx context.Context, couponIssueId uint32, verifyCode string) },
) *FolMobileService {
	return &FolMobileService{
		log:              ctx.NewLoggerHelper("service/fol/mobile"),
		subjectRepo:      subjectRepo,
		journeyRepo:      journeyRepo,
		couponRepo:       couponRepo,
		storeRepo:        storeRepo,
		folCouponService: folCouponService,
	}
}

// GetMyVerifyCode 查看核销码（M1，按受试者身份；NONE/ACTIVE/INACTIVE/VERIFIED 分态响应）。
func (s *FolMobileService) GetMyVerifyCode(ctx context.Context, _ *mobileV1.GetMyVerifyCodeRequest) (*mobileV1.MyVerifyCode, error) {
	// 受试者身份（wechat_user_id）
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}
	s.log.Infof("【FOL-mobile-核销码】userId=%d", operator.UserId)
	// wechat_user_id → subjects → journeys
	journey, err := s.resolveMyActiveJourney(ctx, operator.UserId)
	if err != nil {
		return nil, err
	}
	// 无旅程/无核销码 → NONE（待预约）
	if journey == nil {
		return &mobileV1.MyVerifyCode{VerifyCodeStatus: trans.Ptr("NONE")}, nil
	}
	return s.buildMyVerifyCode(journey), nil
}

// resolveMyActiveJourney 取受试者最相关的旅程（优先 ACTIVE 核销码，其次最近预约；C 端展示当前核销码）。
func (s *FolMobileService) resolveMyActiveJourney(ctx context.Context, wechatUserId uint32) (*ent.FolSubjectJourney, error) {
	// 批量取该用户的签到记录（一人可能参加多场活动）
	subjectIds, err := s.subjectRepo.ListIDsByWechatUserID(ctx, wechatUserId)
	if err != nil {
		return nil, err
	}
	journeys, err := s.journeyRepo.ListBySubjectIds(ctx, subjectIds)
	if err != nil {
		return nil, err
	}
	return pickMostRelevantJourney(journeys), nil
}

// buildMyVerifyCode 旅程 → C 端核销码响应（状态映射 + 明文/图片分态，VERIFIED 防重放不返明文；未到店不返明文）。
func (s *FolMobileService) buildMyVerifyCode(journey *ent.FolSubjectJourney) *mobileV1.MyVerifyCode {
	resp := &mobileV1.MyVerifyCode{
		VerifyCodeStatus:  trans.Ptr(string(journey.VerifyCodeStatus)),
		VerifyQrImageUrl:  journey.VerifyQrImageURL,
		HasArrivedAtStore: trans.Ptr(journey.ArrivedAt != nil),
	}
	// ACTIVE/INACTIVE + 已到店 才返明文；未到店不返核销码（前端展示"请先扫描门店二维码"）
	hasArrived := journey.ArrivedAt != nil
	if hasArrived && (journey.VerifyCodeStatus == folsubjectjourney.VerifyCodeStatusActive || journey.VerifyCodeStatus == folsubjectjourney.VerifyCodeStatusInactive) {
		resp.VerifyCode = journey.VerifyCode
	}
	return resp
}

// GetMyAppointment 查看预约门店信息（M2；wechat_user_id → subjects → journeys → 预约门店，§7.3）。
func (s *FolMobileService) GetMyAppointment(ctx context.Context, _ *mobileV1.GetMyAppointmentRequest) (*mobileV1.MyAppointment, error) {
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}
	s.log.Infof("【FOL-mobile-预约】userId=%d", operator.UserId)
	// wechat_user_id → subjects → journeys
	journey, err := s.resolveMyActiveJourney(ctx, operator.UserId)
	if err != nil {
		return nil, err
	}
	// 无旅程/无预约 → hasAppointment=false
	if journey == nil || journey.AppointedStoreID == nil {
		return &mobileV1.MyAppointment{HasAppointment: trans.Ptr(false)}, nil
	}
	// 查门店信息
	store, err := s.storeRepo.Get(ctx, *journey.AppointedStoreID)
	if err != nil {
		s.log.Warnf("预约门店查询失败 storeId=%d: %s", *journey.AppointedStoreID, err.Error())
		return &mobileV1.MyAppointment{HasAppointment: trans.Ptr(false)}, nil
	}
	// 组装预约信息
	return &mobileV1.MyAppointment{
		HasAppointment:     trans.Ptr(true),
		StoreName:          store.Name,
		StoreAddress:       store.Address,
		StorePhone:         store.Phone,
		CustomerServiceQrUrl: store.CustomerServiceQrUrl,
	}, nil
}

// GetMyCoupons 查看优惠券（M2；wechat_user_id → subjects → journeys → 已发放券，§7.3）。
func (s *FolMobileService) GetMyCoupons(ctx context.Context, _ *mobileV1.GetMyCouponsRequest) (*mobileV1.MyCouponsResponse, error) {
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}
	s.log.Infof("【FOL-mobile-优惠券】userId=%d", operator.UserId)
	// wechat_user_id → subjects → journeys（一人多场活动，全量取券）
	subjectIds, err := s.subjectRepo.ListIDsByWechatUserID(ctx, operator.UserId)
	if err != nil {
		return nil, err
	}
	journeys, err := s.journeyRepo.ListBySubjectIds(ctx, subjectIds)
	if err != nil {
		return nil, err
	}
	if len(journeys) == 0 {
		return &mobileV1.MyCouponsResponse{}, nil
	}
	// journeys.ID 集合 = subject_record_ids → 批量查已发放券（一次性 IN，禁逐条）
	recordIds := make([]uint32, 0, len(journeys))
	for _, j := range journeys {
		recordIds = append(recordIds, j.ID)
	}
	rows, err := s.couponRepo.ListBySubjectRecordIds(ctx, recordIds)
	if err != nil {
		return nil, err
	}
	// 组装 C 端券列表（CV-05；仅 ISSUED 下发可扫券码，CV-R27）
	items := make([]*mobileV1.MyCoupon, 0, len(rows))
	for _, r := range rows {
		items = append(items, buildMyCoupon(r))
	}
	return &mobileV1.MyCouponsResponse{Items: items}, nil
}

// RegenerateCouponQrCode 重新生成券二维码（CV-05 降级兜底：异步任务未完成时用户手动触发）。
// 校验券归属当前用户 → 调用 EnqueueCouponImage 投递 Asynq 任务 → 返回成功。
func (s *FolMobileService) RegenerateCouponQrCode(ctx context.Context, req *mobileV1.RegenerateCouponQrCodeRequest) (*mobileV1.RegenerateCouponQrCodeResponse, error) {
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}
	couponIssueId := req.GetCouponIssueId()
	s.log.Infof("【FOL-mobile-重新生成券码】userId=%d couponIssueId=%d", operator.UserId, couponIssueId)

	// ① 查券记录
	row, err := s.couponRepo.GetByID(ctx, couponIssueId)
	if err != nil {
		return &mobileV1.RegenerateCouponQrCodeResponse{Success: false, Message: "券不存在"}, nil
	}

	// ② 校验归属（券的 subject_record_id 对应当前用户的 journey）
	subjectIds, err := s.subjectRepo.ListIDsByWechatUserID(ctx, operator.UserId)
	if err != nil {
		return nil, err
	}
	journeys, err := s.journeyRepo.ListBySubjectIds(ctx, subjectIds)
	if err != nil {
		return nil, err
	}
	owned := false
	for _, j := range journeys {
		if j.ID == row.SubjectRecordID {
			owned = true
			break
		}
	}
	if !owned {
		return &mobileV1.RegenerateCouponQrCodeResponse{Success: false, Message: "无权操作此券"}, nil
	}

	// ③ 校验状态（仅 ISSUED 可重新生成）
	if string(row.Status) != "ISSUED" {
		return &mobileV1.RegenerateCouponQrCodeResponse{Success: false, Message: "该券状态不允许重新生成"}, nil
	}

	// ④ 校验券码存在
	if row.VerifyCode == nil || *row.VerifyCode == "" {
		return &mobileV1.RegenerateCouponQrCodeResponse{Success: false, Message: "券码不存在"}, nil
	}

	// ⑤ 投递重新生成任务
	if s.folCouponService == nil {
		s.log.Warnf("folCouponService 未注入，无法重新生成券码")
		return &mobileV1.RegenerateCouponQrCodeResponse{Success: false, Message: "服务未就绪"}, nil
	}
	s.folCouponService.EnqueueCouponImage(ctx, couponIssueId, *row.VerifyCode)

	return &mobileV1.RegenerateCouponQrCodeResponse{Success: true, Message: "已提交生成请求，请稍后刷新"}, nil
}

// buildMyCoupon 组装 C 端券（CV-05；仅 ISSUED 下发券码/二维码，USED/EXPIRED 不下发防泄露，CV-R27）。
func buildMyCoupon(r *ent.FolCouponIssue) *mobileV1.MyCoupon {
	coupon := &mobileV1.MyCoupon{
		CouponName:    trans.Ptr(r.CouponName),
		BenefitDesc:   trans.Ptr(r.BenefitDesc),
		ValidFrom:     timestamppb.New(r.ValidFrom),
		ValidUntil:    timestamppb.New(r.ValidUntil),
		Status:        trans.Ptr(string(r.Status)),
		CouponIssueId: trans.Ptr(r.ID),
	}
	// 仅 ISSUED 下发可扫券码（防泄露已消耗券码）
	if string(r.Status) == "ISSUED" {
		if r.VerifyCode != nil {
			coupon.CouponCode = trans.Ptr(*r.VerifyCode)
		}
		if r.VerifyQrImageURL != nil {
			coupon.CouponQrImageUrl = trans.Ptr(*r.VerifyQrImageURL)
		}
	}
	return coupon
}

// pickMostRelevantJourney 选最相关旅程：仅从 APPOINTED 旅程中选取（避免已结束/已完成旅程的核销码被误返回）。
// APPOINTED 中优先 ACTIVE 核销码，其次 INACTIVE，再次最近预约时间。
func pickMostRelevantJourney(journeys []*ent.FolSubjectJourney) *ent.FolSubjectJourney {
	// 状态优先级：ACTIVE(2) > INACTIVE(1) > 其他(0)
	const (
		prioActive   = 2
		prioInactive = 1
	)
	var best *ent.FolSubjectJourney
	bestPrio := -1
	for _, j := range journeys {
		// 只考虑 APPOINTED 状态旅程（排除 ENDED/VERIFIED/REGISTERED 等终态）
		if j.JourneyStatus != folsubjectjourney.JourneyStatusAppointed {
			continue
		}
		prio := 0
		switch j.VerifyCodeStatus {
		case folsubjectjourney.VerifyCodeStatusActive:
			prio = prioActive
		case folsubjectjourney.VerifyCodeStatusInactive:
			prio = prioInactive
		}
		// 取优先级最高者；同优先级取预约时间更近者
		if prio > bestPrio || (prio == bestPrio && best != nil && afterAppointment(j, best)) {
			best = j
			bestPrio = prio
		}
	}
	return best
}

// afterAppointment j 的预约时间是否晚于 best（nil 安全，用于同优先级择近）。
func afterAppointment(j, best *ent.FolSubjectJourney) bool {
	if j.AppointmentTime == nil {
		return false
	}
	if best.AppointmentTime == nil {
		return true
	}
	return j.AppointmentTime.After(*best.AppointmentTime)
}
