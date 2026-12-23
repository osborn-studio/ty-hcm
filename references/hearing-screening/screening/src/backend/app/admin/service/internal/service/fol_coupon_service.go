package service

import (
	"context"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/hibiken/asynq"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/emptypb"

	actV1 "go-wind-admin/api/gen/go/act/service/v1"
	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	folV1 "go-wind-admin/api/gen/go/fol/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/folcouponissue"
	"go-wind-admin/app/admin/service/internal/data/ent/folsubjectjourney"
	appViewer "go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/codegen"
	"go-wind-admin/pkg/oss"
	"go-wind-admin/pkg/qrcodegen"
	"go-wind-admin/pkg/task"
	"go-wind-admin/pkg/middleware/auth"
)

// FolCouponService 优惠券发放服务（FOL 模块 M2，PRD §5.6 FOL-R38~R44 / §7.1 接口 9~11 / §7.2）。
// 纯 helper 结构（不嵌 HTTPServer，对齐 FolVerifyCodeService 范式），由 FollowUpService 薄委托。
// 跨模块读 ACT 券配置（issue_limit/有效期/候选券）经 actCouponRepo 注入，禁跨模块调 ACT service（FOL-R40）。
// 发放上限度量走行锁方案①（设计 §4.4）；券有效期发放时固化（FOL-R44）；每人每券限一张（联合唯一兜底 R39）。
type FolCouponService struct {
	log           *log.Helper
	journeyRepo   *data.FolSubjectJourneyRepo // 状态边界校验（FOL-R41）
	actCouponRepo *data.ActCouponRepo         // 券配置/上限/候选（ACT-09）
	couponRepo    *data.FolCouponIssueRepo    // 发放记录/行锁/使用登记
	minioClient   *oss.MinIOClient            // 券码二维码图片上传（CV-R12）
	taskScheduler TaskScheduler               // Asynq 投递（nil-safe，asynq_server 注入）
}

// NewFolCouponService 构造优惠券发放服务（豁免 ≤4 参数红线）。
func NewFolCouponService(
	ctx *bootstrap.Context,
	journeyRepo *data.FolSubjectJourneyRepo,
	actCouponRepo *data.ActCouponRepo,
	couponRepo *data.FolCouponIssueRepo,
	minioClient *oss.MinIOClient,
) *FolCouponService {
	return &FolCouponService{
		log:           ctx.NewLoggerHelper("service/fol/coupon"),
		journeyRepo:   journeyRepo,
		actCouponRepo: actCouponRepo,
		couponRepo:    couponRepo,
		minioClient:   minioClient,
	}
}

// GenerateCouponCode 生成券核销码（CV-R01，8 位 crypto/rand + 券表内唯一冲突重试 ≤5）。
// 调 codegen.RandomDigits8（公共随机源，与回访核销码 DRY）+ couponRepo.ExistsByVerifyCode 查重。
func (s *FolCouponService) GenerateCouponCode(ctx context.Context) (string, error) {
	// 冲突重试 ≤5 次（券码空间 10^8，安全阈值 n<10^7，CV-R34；不跨表唯一 CV-R11）
	for i := 0; i < 5; i++ {
		code, err := codegen.RandomDigits8()
		if err != nil {
			s.log.Errorf("生成券码随机数失败: %s", err.Error())
			return "", adminV1.ErrorInternalServerError("系统繁忙，请稍后重试")
		}
		exists, err := s.couponRepo.ExistsByVerifyCode(ctx, code)
		if err != nil {
			return "", err
		}
		if !exists {
			return code, nil
		}
	}
	s.log.Errorf("券码生成冲突重试 5 次仍冲突")
	return "", adminV1.ErrorInternalServerError("系统繁忙，请稍后重试")
}

// RegisterTaskScheduler 注入 Asynq 调度器（asynq_server 装配时调用；未注入时券码图片生成降级跳过）。
func (s *FolCouponService) RegisterTaskScheduler(scheduler TaskScheduler) {
	s.taskScheduler = scheduler
}

// EnqueueCouponImage 投递券码二维码图片异步生成任务（发券事务提交后调用，不阻塞；CV-R12）。
// taskScheduler 未注入时降级跳过（券码明文已落库，不影响核销）。
func (s *FolCouponService) EnqueueCouponImage(_ context.Context, couponIssueId uint32, verifyCode string) {
	// scheduler 未注入（未走 asynq_server 装配）→ 降级记日志
	if s.taskScheduler == nil {
		s.log.Warnf("taskScheduler 未注入，券码图片异步生成跳过 couponIssueId=%d", couponIssueId)
		return
	}
	// 投递 Asynq 任务（最大重试 3 次，对齐 ACT-R38 由 asynq 配置保证）
	payload := &task.FolCouponImageTaskData{CouponIssueId: couponIssueId, VerifyCode: verifyCode}
	if err := s.taskScheduler.NewTask(task.FolCouponImageTaskType, payload, asynq.MaxRetry(3)); err != nil {
		s.log.Errorf("投递券码图片任务失败 couponIssueId=%d: %s", couponIssueId, err.Error())
	}
}

// AsyncGenerateCouponImage Asynq handler：渲染券码二维码 → 上传 MinIO → 回写 verify_qr_image_url（CV-R12）。
// 基础设施失败返回 err 交由 Asynq 重试（≤3 次）；载荷非法返回 nil 不重试。
func (s *FolCouponService) AsyncGenerateCouponImage(taskType string, taskData *task.FolCouponImageTaskData) error {
	// 载荷非法：重试无意义，记日志返回 nil
	if taskData == nil || taskData.CouponIssueId == 0 || taskData.VerifyCode == "" {
		s.log.Errorf("[%s] 无效任务载荷", taskType)
		return nil
	}
	// 系统视图上下文（后台任务无用户 JWT）
	ctx := appViewer.NewSystemViewerContext(context.Background())
	// 渲染并上传（失败交 Asynq 重试）
	downloadUrl, err := s.renderAndUploadCouponPng(ctx, taskType, taskData)
	if err != nil {
		return err
	}
	// 回写 verify_qr_image_url（失败交 Asynq 重试）
	return s.couponRepo.UpdateVerifyQrImageURL(ctx, taskData.CouponIssueId, downloadUrl)
}

// renderAndUploadCouponPng 渲染券码二维码 PNG 并上传 MinIO，返回下载 URL（CV-R12）。
// 二维码内容=类型标签 JSON（CV-R03），footer=券名（核销时人眼辨认）。
func (s *FolCouponService) renderAndUploadCouponPng(ctx context.Context, taskType string, taskData *task.FolCouponImageTaskData) (string, error) {
	// 内容包类型标签 JSON，扫码端按 t=VC 路由到券核销流（CV-R03）
	content := fmt.Sprintf(`{"t":"VC","code":"%s"}`, taskData.VerifyCode)
	footer := s.fetchCouponNameForFooter(ctx, taskData.CouponIssueId)
	pngData, err := qrcodegen.RenderQrPng(content, footer)
	if err != nil {
		s.log.Errorf("渲染券码二维码失败 couponIssueId=%d: %s", taskData.CouponIssueId, err.Error())
		return "", err
	}
	// 上传 MinIO（固定对象键覆盖写，regenerate 复用同路径）
	objectName := fmt.Sprintf("coupon/qrcode/%d.png", taskData.CouponIssueId)
	_, _, downloadUrl, err := s.minioClient.UploadFile(ctx, oss.ContentTypeToBucketName("image/png"), objectName, "image/png", pngData)
	if err != nil {
		s.log.Errorf("[%s] 上传券码图片失败 couponIssueId=%d: %s", taskType, taskData.CouponIssueId, err.Error())
		return "", err
	}
	return downloadUrl, nil
}

// fetchCouponNameForFooter 取券名（QR 落款；查不到返空字符串不阻塞渲染）。
func (s *FolCouponService) fetchCouponNameForFooter(ctx context.Context, couponIssueId uint32) string {
	// coupon_issues.coupon_name（发放时固化的快照）
	row, err := s.couponRepo.GetByID(ctx, couponIssueId)
	if err != nil || row == nil {
		return ""
	}
	return row.CouponName
}

// IssueCoupon 优惠券发放（FOL-06/M2，行锁方案①，PRD §5.6 FOL-R38~R44）。
func (s *FolCouponService) IssueCoupon(ctx context.Context, req *folV1.IssueCouponRequest) (*folV1.CouponIssue, error) {
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	recordId := req.GetSubjectRecordId()
	couponId := req.GetCouponId()
	s.log.Infof("【回访管理-发放券】record=%d coupon=%d operator=%d", recordId, couponId, operator.UserId)

	// ① 状态边界校验（FOL-R41：允许 PENDING_FOLLOWUP/APPOINTED/ENDED；VERIFIED/PURCHASED 终态拒）
	journey, err := s.journeyRepo.GetByID(ctx, recordId)
	if err != nil {
		return nil, err
	}
	if !isIssuableJourneyStatus(journey.JourneyStatus) {
		return nil, adminV1.ErrorBadRequest("该受试者已结束转化，不可发放优惠券")
	}

	// ② 券配置读（R38/R40/R44）：存活校验 + 同活动防御
	coupon, err := s.actCouponRepo.Get(ctx, couponId)
	if err != nil {
		return nil, err
	}
	if coupon.GetActivityId() != journey.ActivityID {
		// 候选券已按活动过滤（ListIssuableCoupons），此处防御越界券
		return nil, adminV1.ErrorBadRequest("该优惠券配置已失效")
	}

	// ③ 有效期固化计算（FOL-R44）
	now := time.Now()
	validUntil, err := s.calcValidUntil(coupon, now)
	if err != nil {
		return nil, err
	}

	// ④ 发放事务（方案①，设计 §4.4）：行锁 COUNT → 比对 issue_limit → INSERT（禁两步法）
	issueLimit := coupon.GetIssueLimit()
	tenantId := journeyTenantId(journey)
	params := &data.CouponIssueCreateParams{
		SubjectRecordId: recordId,
		ActivityId:      journey.ActivityID,
		CouponId:        couponId,
		CouponName:      coupon.GetName(),
		BenefitDesc:     coupon.GetBenefitDesc(),
		ValidFrom:       now,
		ValidUntil:      validUntil,
		IssuedBy:        operator.UserId,
		TenantId:        tenantId,
	}
	created, err := s.runIssueTx(ctx, couponId, issueLimit, params)
	if err != nil {
		return nil, err
	}
	// 事务后投递券码图片异步生成（CV-R12；nil-safe，taskScheduler 未注入则跳过，券码明文已落库不影响核销）
	s.EnqueueCouponImage(ctx, created.ID, params.VerifyCode)
	return s.couponRepo.ToDTO(created), nil
}

// runIssueTx 发放事务：行锁 COUNT → 上限比对 → INSERT（联合唯一冲突 → "该受试者已领取此券" R39）。
func (s *FolCouponService) runIssueTx(ctx context.Context, couponId, issueLimit uint32, p *data.CouponIssueCreateParams) (*ent.FolCouponIssue, error) {
	var created *ent.FolCouponIssue
	err := data.WithTx(ctx, s.couponRepo.Client().Client(), func(tx *ent.Tx) error {
		// ③④ 方案①：FOR UPDATE 锁 coupon_id 行 + COUNT（同事务串行化"判定<limit 与 INSERT"）
		issued, err := s.couponRepo.LockAndCountInTx(ctx, tx, couponId)
		if err != nil {
			return err
		}
		// ⑥ 上限拦截（issue_limit=0 视为「无上限」不拦截；事务外当前读入，设计 §4.4 note 接受微延迟）
		if issueLimit > 0 && uint32(issued) >= issueLimit {
			return adminV1.ErrorBadRequest("已达发放上限")
		}
		// ⑦ 生成券核销码（CV-R01/R10，事务内生成随 INSERT 同事务落库，防事务后崩溃丢码）
		verifyCode, err := s.GenerateCouponCode(ctx)
		if err != nil {
			return err
		}
		p.VerifyCode = verifyCode
		// ⑧ INSERT 发放记录（联合唯一冲突由 repo 映射"该受试者已领取此券"）
		created, err = s.couponRepo.CreateInTx(ctx, tx, p)
		return err
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// calcValidUntil 券有效期固化（FOL-R44）：FIXED_DATE→配置 valid_until（过期则拒）；RELATIVE_DAYS→发放日+valid_days。
func (s *FolCouponService) calcValidUntil(coupon *actV1.ActivityCoupon, now time.Time) (time.Time, error) {
	switch coupon.GetValidityType() {
	case actV1.ActivityCoupon_FIXED_DATE:
		vu := coupon.GetValidUntil()
		if vu == nil {
			// FIXED_DATE 缺 valid_until = 配置异常，视为失效
			return time.Time{}, adminV1.ErrorBadRequest("该优惠券配置已失效")
		}
		validUntil := vu.AsTime()
		if validUntil.Before(now) {
			return time.Time{}, adminV1.ErrorBadRequest("该优惠券已过有效期，无法发放")
		}
		return validUntil, nil
	case actV1.ActivityCoupon_RELATIVE_DAYS:
		return now.AddDate(0, 0, int(coupon.GetValidDays())), nil
	default:
		return time.Time{}, adminV1.ErrorBadRequest("该优惠券配置已失效")
	}
}

// ListIssuedCoupons 已发放券列表（接口10；券快照+状态+有效期）。
func (s *FolCouponService) ListIssuedCoupons(ctx context.Context, req *folV1.ListIssuedCouponsRequest) (*folV1.ListIssuedCouponsResponse, error) {
	items, err := s.couponRepo.ListBySubjectRecordId(ctx, req.GetSubjectRecordId())
	if err != nil {
		return nil, err
	}
	return &folV1.ListIssuedCouponsResponse{Items: items}, nil
}

// ListIssuableCoupons 活动候选券（接口11；本活动券配置 + 已发放/上限聚合，FOL-R40）。
func (s *FolCouponService) ListIssuableCoupons(ctx context.Context, req *folV1.ListIssuableCouponsRequest) (*folV1.ListIssuableCouponsResponse, error) {
	activityId := req.GetActivityId()
	s.log.Infof("【回访管理-候选券】activity=%d", activityId)
	// 候选券（存活，R38）
	coupons, err := s.actCouponRepo.ListByActivity(ctx, activityId)
	if err != nil {
		return nil, err
	}
	if len(coupons) == 0 {
		// 活动无候选券 → 空列表（前端提示"该活动暂无可发放的优惠券"）
		return &folV1.ListIssuableCouponsResponse{}, nil
	}
	// 已发放数批量聚合（本模块 CountIssuedByCouponIds，按租户+券；单次 GroupBy 禁循环查库）
	couponIds := make([]uint32, 0, len(coupons))
	tenantId := operatorTenantId(ctx)
	for _, c := range coupons {
		couponIds = append(couponIds, c.GetId())
	}
	issuedMap, err := s.couponRepo.CountByCouponIds(ctx, tenantId, couponIds)
	if err != nil {
		return nil, err
	}
	// 组装候选券（含 issuedCount/issueLimit，前端按 issuedCount<issueLimit + 未发放置灰）
	items := make([]*folV1.IssuableCoupon, 0, len(coupons))
	for _, c := range coupons {
		items = append(items, &folV1.IssuableCoupon{
			CouponId:     trans.Ptr(c.GetId()),
			Name:         trans.Ptr(c.GetName()),
			BenefitDesc:  trans.Ptr(c.GetBenefitDesc()),
			ValidityType: trans.Ptr(c.GetValidityType().String()),
			ValidUntil:   c.ValidUntil,
			ValidDays:    trans.Ptr(c.GetValidDays()),
			IssueLimit:   trans.Ptr(c.GetIssueLimit()),
			IssuedCount:  trans.Ptr(uint32(issuedMap[c.GetId()])),
		})
	}
	return &folV1.ListIssuableCouponsResponse{Items: items}, nil
}

// resolveAlreadyUsedOrExpired 核销 affected=0 时查行区分 USED 幂等 / EXPIRED 拒绝（CV-R07）。
// 返回 alreadyUsed：true=并发下已被核销（幂等）；EXPIRED 返业务异常。
func (s *FolCouponService) resolveAlreadyUsedOrExpired(ctx context.Context, couponIssueId uint32) (bool, error) {
	row, err := s.couponRepo.GetByID(ctx, couponIssueId)
	if err != nil {
		return false, err
	}
	switch row.Status {
	case folcouponissue.StatusUsed:
		// 并发下已被核销，幂等成功（CV-R07）
		return true, nil
	case folcouponissue.StatusExpired:
		return false, adminV1.ErrorBadRequest("券已过期")
	default:
		s.log.Errorf("券核销异常状态 issue=%d status=%s", couponIssueId, row.Status)
		return false, adminV1.ErrorInternalServerError("register coupon use failed")
	}
}

// registerUseCore 券核销条件更新核心（CV-R05/R07）：RegisterUseInTx → affected 区分。
// 返回 alreadyUsed：true=并发下已被他人核销（幂等）；false=本次 ISSUED→USED 成功。不含归属校验（caller 负责）。
func (s *FolCouponService) registerUseCore(ctx context.Context, subjectRecordId, couponIssueId uint32) (bool, error) {
	// 条件更新 WHERE id AND subject_record_id AND status=ISSUED → USED+used_at
	var affected int
	err := data.WithTx(ctx, s.couponRepo.Client().Client(), func(tx *ent.Tx) error {
		var e error
		affected, e = s.couponRepo.RegisterUseInTx(ctx, tx, subjectRecordId, couponIssueId)
		return e
	})
	if err != nil {
		return false, err
	}
	if affected > 0 {
		// 本次核销成功
		return false, nil
	}
	// affected=0：查行区分幂等/拒绝
	return s.resolveAlreadyUsedOrExpired(ctx, couponIssueId)
}

// RegisterCouponUse 券使用登记（内部 VER-03 调；ISSUED→USED+usedAt，幂等，FOL-R42）。
// 归属校验（P1-2 IDOR）+ 核销核心（复用 registerUseCore，DRY）；VER-03 契约返 Empty（不区分 alreadyUsed）。
func (s *FolCouponService) RegisterCouponUse(ctx context.Context, req *folV1.RegisterCouponUseRequest) (*emptypb.Empty, error) {
	issueId := req.GetCouponIssueId()
	subjectRecordId := req.GetSubjectRecordId()
	s.log.Infof("【回访管理-券使用登记】subjectRecord=%d issue=%d", subjectRecordId, issueId)
	// 归属校验（P1-2）：券必须归属路径上的 subject_record（防 IDOR/跨券登记）
	owner, err := s.couponRepo.GetByID(ctx, issueId)
	if err != nil {
		return nil, err
	}
	if owner.SubjectRecordID != subjectRecordId {
		// 不泄露券存在，按记录不存在处理
		return nil, adminV1.ErrorNotFound("券使用登记记录不存在")
	}
	// 核销核心（幂等/EXPIRED，CV-R05/R07；VER-03 契约不区分 alreadyUsed）
	if _, err := s.registerUseCore(ctx, subjectRecordId, issueId); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// checkCouponVerifiable CV-R04 核销前置校验（不校验 journey 状态 CV-R08）。
// 返回 isUsed（true=USED 幂等命中）/ err（EXPIRED 或已过 validUntil 返业务异常）；ISSUED 有效返 (false,nil)。
func (s *FolCouponService) checkCouponVerifiable(issue *ent.FolCouponIssue, now time.Time) (bool, error) {
	// USED：幂等命中（CV-R07）
	if issue.Status == folcouponissue.StatusUsed {
		return true, nil
	}
	// EXPIRED：拒绝
	if issue.Status == folcouponissue.StatusExpired {
		return false, adminV1.ErrorBadRequest("券已过期")
	}
	// ISSUED：主动校验有效期（CV-R04③，不依赖系统 EXPIRED 任务；valid_until 值类型用 IsZero 判零）
	if !issue.ValidUntil.IsZero() && issue.ValidUntil.Before(now) {
		return false, adminV1.ErrorBadRequest("券已过期")
	}
	return false, nil // ISSUED 且在有效期内
}

// UseCouponByCode 按券码核销单张券（CV-02 核心；反查→CV-R04校验→registerUseCore）。
// 返回 proto CouponIssue（经 mapper 正确映射 status/couponName/usedAt）+ alreadyUsed；subject_no JOIN 由 FollowUpService。不校验 journey（CV-R08）。
func (s *FolCouponService) UseCouponByCode(ctx context.Context, couponCode string, operatorId uint32) (*folV1.CouponIssue, bool, error) {
	s.log.Infof("【券核销-useByCode】couponCode=%s operator=%d", couponCode, operatorId)
	issue, err := s.couponRepo.GetByCouponCode(ctx, couponCode) // 反查券 CV-R02
	if err != nil {
		return nil, false, err
	}
	// CV-R04 前置校验（不校验 journey CV-R08）
	if isUsed, err := s.checkCouponVerifiable(issue, time.Now()); isUsed || err != nil {
		return s.couponRepo.ToDTO(issue), isUsed, err
	}
	alreadyUsed, err := s.registerUseCore(ctx, issue.SubjectRecordID, issue.ID) // 核销核心+并发兜底
	if err != nil {
		return nil, false, err
	}
	updated, err := s.couponRepo.GetByID(ctx, issue.ID) // 重读最新状态
	if err != nil {
		return nil, false, err
	}
	return s.couponRepo.ToDTO(updated), alreadyUsed, nil
}

// GetCouponByCode 按券码反查券（CV-R16，只读预览；返回 proto CouponIssue，JOIN 由 FollowUpService 组装）。
func (s *FolCouponService) GetCouponByCode(ctx context.Context, couponCode string) (*folV1.CouponIssue, error) {
	issue, err := s.couponRepo.GetByCouponCode(ctx, couponCode)
	if err != nil {
		return nil, err
	}
	return s.couponRepo.ToDTO(issue), nil
}

// ListCouponIssues 优惠券发放记录查询（CV-03；分页+过滤 activityId/status，按发放时间倒序）。
// 返回 proto CouponIssue 列表+总数；subject_no/activity_name JOIN 与绑定驱动可见性由 FollowUpService 组装。
func (s *FolCouponService) ListCouponIssues(ctx context.Context, activityId uint32, status string, recordIds []uint32, page, pageSize int) ([]*folV1.CouponIssue, int, error) {
	query := s.couponRepo.Client().Client().FolCouponIssue.Query()
	// 过滤：活动 + 状态 + 受试记录（可见性/subjectNo 收敛产生的 recordIds）
	if activityId > 0 {
		query = query.Where(folcouponissue.ActivityIDEQ(activityId))
	}
	if status != "" {
		query = query.Where(folcouponissue.StatusEQ(folcouponissue.Status(status)))
	}
	if len(recordIds) > 0 {
		query = query.Where(folcouponissue.SubjectRecordIDIn(recordIds...))
	}
	// 总数（克隆查询避免影响分页 query）
	total, err := query.Clone().Count(ctx)
	if err != nil {
		s.log.Errorf("统计发放记录失败: %s", err.Error())
		return nil, 0, adminV1.ErrorInternalServerError("count coupon issues failed")
	}
	// 分页 + 按发放时间倒序
	if pageSize > 0 {
		query = query.Offset((page - 1) * pageSize).Limit(pageSize)
	}
	rows, err := query.Order(folcouponissue.ByIssuedAt(sql.OrderDesc())).All(ctx)
	if err != nil {
		s.log.Errorf("查询发放记录失败: %s", err.Error())
		return nil, 0, adminV1.ErrorInternalServerError("list coupon issues failed")
	}
	return s.couponRepo.ToDTOs(rows), total, nil
}


// CountIssuedByCouponIds 按 couponId 批量查已发放数（service 层契约，§7.2；ACT-13 BFF 聚合"已发放/上限"）。
// 禁 repo 跨包：本方法对外暴露 FOL 的发放统计能力，ACT/BFF 经此聚合（ACT 只提供 issue_limit 上限）。
func (s *FolCouponService) CountIssuedByCouponIds(ctx context.Context, tenantId uint32, ids []uint32) (map[uint32]int, error) {
	return s.couponRepo.CountByCouponIds(ctx, tenantId, ids)
}

// isIssuableJourneyStatus 发放允许的旅程状态（FOL-R41：未进入 VERIFIED/PURCHASED 终态）。
func isIssuableJourneyStatus(s folsubjectjourney.JourneyStatus) bool {
	switch s {
	case folsubjectjourney.JourneyStatusPendingFollowup,
		folsubjectjourney.JourneyStatusAppointed,
		folsubjectjourney.JourneyStatusEnded:
		return true
	}
	return false
}

// journeyTenantId 取旅程租户（锚定受试者租户；nil 安全回退 0）。
func journeyTenantId(journey *ent.FolSubjectJourney) uint32 {
	if journey.TenantID != nil {
		return *journey.TenantID
	}
	return 0
}

// operatorTenantId 取操作人租户（ListIssuable 候选券聚合用）。
func operatorTenantId(ctx context.Context) uint32 {
	if operator, err := auth.FromContext(ctx); err == nil {
		return operator.GetTenantId()
	}
	return 0
}
