package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/go-kratos/kratos/v2/log"
	kerrors "github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/transport"
	"github.com/redis/go-redis/v9"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	mobileV1 "go-wind-admin/api/gen/go/mobile/service/v1"
	questionnaireV1 "go-wind-admin/api/gen/go/questionnaire/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	entsubject "go-wind-admin/app/admin/service/internal/data/ent/subject"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/middleware/auth"
)

// SurveyService C 端问卷填写服务(受试者小程序端,6 端点)。
// 取受试者用 auth.FromContext;查询前 viewer.NewSystemViewerContext 绕过 TenantPrivacy;
// tenant_id 由各端点显式写入(取自 ACT 活动上下文 ActivityContext);错误用 mobileV1。
type SurveyService struct {
	log                   *log.Helper
	subjectRepo           *data.SubjectRepo
	subjectAnswerRepo     *data.SubjectAnswerRepo
	questionnaireRepo     *data.QuestionnaireRepo
	questionnaireItemRepo *data.QuestionnaireItemRepo
	problemRepo           *data.ProblemRepo
	activityService       *service.ActivityService
	followUpService       *service.FollowUpService // FOL 旅程宿主创建（签到→journey 1:1，task 0007）
	rdb                   *redis.Client
	// 幂等去重 + 分级限流(0008)
	dedup      *deduper
	rlSubmit   *rateLimiter
	rlCheckIn  *rateLimiter
	rlConsent  *rateLimiter
	rlReadOnly *rateLimiter
}

// NewSurveyService 构造 C 端问卷服务(构造函数豁免 ≤4 参数红线,对齐 QUE 决策)。
// 数据源为 ACT 活动上下文(替换 survey.yaml mock,PRD §7.4):activityService.ResolveActivityContext。
func NewSurveyService(
	ctx *bootstrap.Context,
	subjectRepo *data.SubjectRepo,
	subjectAnswerRepo *data.SubjectAnswerRepo,
	questionnaireRepo *data.QuestionnaireRepo,
	questionnaireItemRepo *data.QuestionnaireItemRepo,
	problemRepo *data.ProblemRepo,
	activityService *service.ActivityService,
	followUpService *service.FollowUpService,
	rdb *redis.Client,
) *SurveyService {
	return &SurveyService{
		log:                   ctx.NewLoggerHelper("survey/service/mobile-service"),
		subjectRepo:           subjectRepo,
		subjectAnswerRepo:     subjectAnswerRepo,
		questionnaireRepo:     questionnaireRepo,
		questionnaireItemRepo: questionnaireItemRepo,
		problemRepo:           problemRepo,
		activityService:       activityService,
		followUpService:       followUpService,
		rdb:                   rdb,
		// dedup TTL 10min;限流分级(0008 常量)
		dedup:      newDeduper(rdb, 600),
		rlSubmit:   newRateLimiter(rdb, rateWindowSec, rateSubmit),
		rlCheckIn:  newRateLimiter(rdb, rateWindowSec, rateCheckIn),
		rlConsent:  newRateLimiter(rdb, rateWindowSec, rateConsent),
		rlReadOnly: newRateLimiter(rdb, rateWindowSec, rateReadOnly),
	}
}

// withViewer 注入 SystemViewer(绕过 TenantPrivacy),受试者行级隔离靠应用层 wechat_user_id 过滤。
func (s *SurveyService) withViewer(ctx context.Context) context.Context {
	return viewer.NewSystemViewerContext(ctx)
}

// markQuestionnaireUsedBestEffort 触发 QUE D-06 锁定(独立 best-effort 事务,永远 success)。
// 复刻 QuestionnaireService.MarkQuestionnaireUsed 的语义;失败仅 log.Error,不回滚答卷(RR-D01)。
func (s *SurveyService) markQuestionnaireUsedBestEffort(ctx context.Context, questionnaireID uint32) {
	// 跨表事务:复用 questionnaireRepo.Client + data.WithTx + MarkUsedInTx
	if err := data.WithTx(ctx, s.questionnaireRepo.Client(), func(tx *ent.Tx) error {
		_, err := s.questionnaireRepo.MarkUsedInTx(ctx, tx, questionnaireID)
		return err
	}); err != nil {
		// best-effort:不阻断答卷主流程(懒判定兜底)
		s.log.Errorf("MarkQuestionnaireUsed 失败(不回滚答卷,懒判定兜底): %v", err)
	}
}

// resolveActivityAndQuestionnaire 共享校验:activityCode 格式 + ACT 活动 status 可作答 + 问卷可作答态(CQUE-01/02)。
// 切源:改调 ActivityService.ResolveActivityContext 读 sys_act_activities(替换 survey.yaml mock,PRD §7.4)。
// 返回的问卷可为 nil:活动未配置问卷是合法配置(计划 203834 解耦),此时签到后直接走同意→检测室。
func (s *SurveyService) resolveActivityAndQuestionnaire(ctx context.Context, code string) (*service.ActivityContext, *ent.Questionnaire, error) {
	// 校验活动编码格式
	if err := validateActivityCode(code); err != nil {
		return nil, nil, err
	}
	// SystemViewer:跨租户按 code 解析活动(绕过 TenantPrivacy)
	ctx = s.withViewer(ctx)
	// 读 ACT 真实活动上下文(adminV1 错→包装 mobileV1,防跨域错误码泄漏)
	act, err := s.activityService.ResolveActivityContext(ctx, code)
	if err != nil {
		return nil, nil, wrapActivityResolveError(err)
	}
	// status 映射 enabled:DRAFT/ENDED/CLOSED→404(ACT-R13 统一文案,不区分原因防遍历)
	if !isActivityEnabled(act.Status) {
		return nil, nil, mobileV1.ErrorNotFound("活动不存在或已结束")
	}
	// 活动未配置问卷:合法配置,不回查问卷直接返回(q=nil)
	if act.QuestionnaireId == 0 {
		return act, nil, nil
	}
	// 回查问卷状态(软禁用/DRAFT 拦截);survey 据 questionnaireId 自读 QUE struct_version 快照(不读 ACT BR-01 快照)
	q, err := s.loadPublishedQuestionnaire(ctx, act.QuestionnaireId)
	if err != nil {
		return nil, nil, err
	}
	return act, q, nil
}

// loadPublishedQuestionnaire 取问卷并校验可作答:软禁用→404;DRAFT→412;PUBLISHED/LOCKED 放行(LOCKED 不拦截 C 端,S10)。
func (s *SurveyService) loadPublishedQuestionnaire(ctx context.Context, questionnaireID uint32) (*ent.Questionnaire, error) {
	// SystemViewer 回查(绕过租户隐私)
	q, err := s.questionnaireRepo.GetOne(s.withViewer(ctx), questionnaireID)
	if err != nil {
		// QUE repo 返 adminV1 错,统一用户视角"问卷不可用"
		s.log.Errorf("get questionnaire failed: %v", err)
		return nil, mobileV1.ErrorNotFound("问卷不存在或不可用")
	}
	// 软禁用(is_enabled=false)→404
	if !derefBool(q.IsEnabled) {
		return nil, mobileV1.ErrorNotFound("问卷不存在或不可用")
	}
	// DRAFT→412(PUBLISHED/LOCKED 放行)
	if string(q.Status) == "DRAFT" {
		return nil, mobileV1.ErrorPreconditionFailed("问卷未发布,无法作答")
	}
	return q, nil
}

// mustCreateSubject 生成 HS 号 + INSERT,subject_no 碰撞重试≤3(RR-I01);返 nil=重试耗尽(调用方 500)。
func mustCreateSubject(s *SurveyService, ctx context.Context, act *service.ActivityContext, wechatUserID uint32) *ent.Subject {
	const maxRetry = 3
	// 重试循环:每次 tryCreateSubject,成功即返
	for i := 0; i < maxRetry; i++ {
		if sub := s.tryCreateSubject(ctx, act, wechatUserID); sub != nil {
			return sub
		}
	}
	s.log.Errorf("create subject failed after %d retries", maxRetry)
	return nil
}

// tryCreateSubject 单次尝试:生成 HS 号 + INSERT;成功/并发签到返实体,碰撞或失败返 nil 触发重试。
func (s *SurveyService) tryCreateSubject(ctx context.Context, act *service.ActivityContext, wechatUserID uint32) *ent.Subject {
	// 生成 HS 号(crypto/rand,失败返 nil 重试)
	no, err := generateSubjectNo()
	if err != nil {
		s.log.Errorf("generate subject_no failed: %v", err)
		return nil
	}
	// tenant_id 显式写入(SystemViewer 不自动注入,RR-V01);activity_id 回填真实主键(原恒 NULL,闭合 TODO-02;answer 经 subject 透传)
	created, err := s.subjectRepo.Create(ctx, &ent.Subject{
		SubjectNo:       no,
		WechatUserID:    wechatUserID,
		ActivityID:      &act.Id,
		ActivityCode:    act.Code,
		QuestionnaireID: act.QuestionnaireId,
		TenantID:        &act.TenantId,
	})
	if err == nil {
		return created
	}
	// 唯一冲突:并发签到返原号(幂等);subject_no 碰撞返 nil 重试;其他错误返 nil
	return s.handleSubjectCreateConflict(ctx, act, wechatUserID, err)
}

// handleSubjectCreateConflict 处理 Create 错误:唯一冲突判并发签到/碰撞,其他错误 log。
func (s *SurveyService) handleSubjectCreateConflict(ctx context.Context, act *service.ActivityContext, wechatUserID uint32, err error) *ent.Subject {
	// 非唯一冲突:记录并返 nil
	if !ent.IsConstraintError(err) {
		s.log.Errorf("create subject failed: %v", err)
		return nil
	}
	// (activity_code,wechat_user_id) 并发签到→幂等返原号
	if ex, _ := s.subjectRepo.GetByActivityAndUser(ctx, act.Code, wechatUserID); ex != nil {
		return ex
	}
	// 否则视为 subject_no 碰撞→返 nil 触发上层重试
	return nil
}

// toCheckInResponse 组装签到响应(sub=nil 兜底空响应,调用方应已 500)。
// questionnaire_id==0 表示活动未配置问卷,hasQuestionnaire=false 供前端签到后直接分流至同意页→检测室。
func toCheckInResponse(sub *ent.Subject) *mobileV1.CheckInResponse {
	if sub == nil {
		return &mobileV1.CheckInResponse{}
	}
	return &mobileV1.CheckInResponse{
		SubjectId:        sub.ID,
		SubjectNo:        sub.SubjectNo,
		QuestionnaireId:  sub.QuestionnaireID,
		HasQuestionnaire: sub.QuestionnaireID != 0,
	}
}

// buildReturningCheckInResponse 组装重入签到响应:幂等命中老受试者时附加完成态字段
// (answered/next_route/consented),供前端跳过作答流程直接分流(计划 942720)。
func (s *SurveyService) buildReturningCheckInResponse(ctx context.Context, sub *ent.Subject) *mobileV1.CheckInResponse {
	resp := toCheckInResponse(sub)
	// 知情同意留痕:consent_at 非空即已同意(实体在手,零额外查询)
	resp.Consented = sub.ConsentAt != nil
	// 活动未配置问卷:无卷可答,answered 恒 false,不查答卷表
	if sub.QuestionnaireID == 0 {
		return resp
	}
	// 复用答卷终态表唯一口径查询(行存在即已提交;未命中返回 nil,nil)
	answer, err := s.subjectAnswerRepo.GetBySubjectAndQuestionnaire(ctx, sub.ID, sub.QuestionnaireID)
	if err != nil {
		// 完成态是增强字段,查询失败降级未完成(fail-open):签到主流程不因此 500;
		// 已完成用户误入作答页仍被提交时 409 重复拦截兜底分流
		s.log.Errorf("签到重入回查答卷失败 subjectId=%d questionnaireId=%d: %s(降级 answered=false)", sub.ID, sub.QuestionnaireID, err.Error())
		return resp
	}
	// 答卷已提交:回填完成态与分流去向(next_route 取计分落库值)
	if answer != nil {
		resp.Answered = true
		resp.NextRoute = derefStr(answer.NextRoute)
	}
	return resp
}

// rlKey 构造限流 key(维度 wechat_user_id)。
func rlKey(endpoint string, userID uint32) string {
	return fmt.Sprintf("survey:rl:%d:%s", userID, endpoint)
}

// derefBool 安全解引用 *bool(nil 视为 false)。
func derefBool(b *bool) bool {
	if b == nil {
		return false
	}
	return *b
}

// isActivityEnabled 活动是否可作答:仅 PUBLISHED/IN_PROGRESS 启用(其余→survey 404,ACT-R13)。
func isActivityEnabled(status string) bool {
	// 已发布 + 进行中 可签到/答卷;草稿/已结束/已关闭 不可
	return status == "PUBLISHED" || status == "IN_PROGRESS"
}

// buildActivityLocation 拼活动地点展示串:placeName 优先,缺省回退 address,皆空返 ""(PRD §7.4)。
func buildActivityLocation(placeName, address string) string {
	// 地点名称优先(展示口径以 placeName 为准)
	if placeName != "" {
		return placeName
	}
	// 无地点名称则回退详细地址
	return address
}

// wrapActivityResolveError 把 ACT 域(adminV1)解析错映射为 mobile 域错误。
// NotFound(404)→统一 404(防遍历探测活动状态,ACT-R13);其余(DB 异常)→500 利于运维告警。
func wrapActivityResolveError(err error) error {
	// 无错直返
	if err == nil {
		return nil
	}
	// 提取 kratos 错误按 HTTP 状态判别(跨 adminV1/mobileV1 通用)
	var ke *kerrors.Error
	if errors.As(err, &ke) && ke.Code == 404 {
		return mobileV1.ErrorNotFound("活动不存在或已结束")
	}
	// 其余(DB 异常等)→500
	return mobileV1.ErrorInternalServerError("resolve activity failed")
}

// ========== SurveyHTTPServer 接口实现 ==========

// ResolveActivity CQUE-01 扫码入场与活动识别。
func (s *SurveyService) ResolveActivity(ctx context.Context, req *mobileV1.GetActivityRequest) (*mobileV1.ActivityInfo, error) {
	s.log.Infof("【survey-ResolveActivity】请求=%s", req.String())
	// 入口校验
	if req == nil {
		return nil, mobileV1.ErrorBadRequest("invalid parameter")
	}
	// 取受试者(JWT,状态机前置:GET /activities 须登录,c_mini §7.2 全端点强制 JWT)
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}
	// 限流(只读 60/min/user,B7 限流先于业务校验,与 GetQuestionnaire/GetResult 同桶)
	if ok, retry, _ := s.rlReadOnly.allow(ctx, rlKey("activity", operator.UserId)); !ok {
		return nil, tooManyRequests("resolve-activity", retry)
	}
	// 解析活动 + 问卷已发布(共享校验:格式/存在/enabled/状态);q=nil 表示活动未配置问卷
	act, q, err := s.resolveActivityAndQuestionnaire(ctx, req.GetActivityCode())
	if err != nil {
		return nil, err
	}
	return buildActivityInfo(act, q), nil
}

// buildActivityInfo 组装活动上下文响应;q=nil(未配置问卷)时问卷三字段留空并置 hasQuestionnaire=false。
func buildActivityInfo(act *service.ActivityContext, q *ent.Questionnaire) *mobileV1.ActivityInfo {
	info := &mobileV1.ActivityInfo{
		ActivityId:   act.Id, // 真实活动主键(≠0,闭合 PRD §7.4 验收;原 mock 恒 0)
		ActivityName: act.Name,
		Location:     buildActivityLocation(act.PlaceName, act.Address),
	}
	// 未配置问卷:三个问卷字段保持零值,hasQuestionnaire=false 供前端显式分流
	if q == nil {
		return info
	}
	info.QuestionnaireId = act.QuestionnaireId
	info.QuestionnaireName = q.Name
	info.QuestionnaireStatus = string(q.Status)
	info.HasQuestionnaire = true
	return info
}

// CheckIn CQUE-02 签到与受试者身份建立(幂等)。
func (s *SurveyService) CheckIn(ctx context.Context, req *mobileV1.CheckInRequest) (*mobileV1.CheckInResponse, error) {
	s.log.Infof("【survey-CheckIn】请求=%s", req.String())
	// 入口校验
	if req == nil {
		return nil, mobileV1.ErrorBadRequest("invalid parameter")
	}
	// 取受试者(JWT)
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}
	// 限流(check-in 20/min/user,B7 限流先于业务校验)
	if ok, retry, _ := s.rlCheckIn.allow(ctx, rlKey("checkin", operator.UserId)); !ok {
		return nil, tooManyRequests("check-in", retry)
	}
	// 解析活动 + 问卷已发布
	act, _, err := s.resolveActivityAndQuestionnaire(ctx, req.GetActivityCode())
	if err != nil {
		return nil, err
	}
	// SystemViewer 查询 + 签到幂等
	ctx = s.withViewer(ctx)
	existing, err := s.subjectRepo.GetByActivityAndUser(ctx, act.Code, operator.UserId)
	if err != nil {
		return nil, err
	}
	// 已签到→返回原 HS 号(幂等),并附完成态字段供前端重入直达分流(计划 942720)
	if existing != nil {
		return s.buildReturningCheckInResponse(ctx, existing), nil
	}
	// 未签到→生成 HS 号 + INSERT(冲突重试≤3);nil=重试耗尽→500
	sub := mustCreateSubject(s, ctx, act, operator.UserId)
	if sub == nil {
		return nil, mobileV1.ErrorInternalServerError("check-in failed, please retry")
	}
	// 创建旅程状态宿主记录（1:1 关联签到，FOL 上游写入第一环；best-effort 不阻塞签到，幂等防重复）
	s.ensureJourneyBestEffort(ctx, sub.ID, act)
	return toCheckInResponse(sub), nil
}

// ensureJourneyBestEffort 创建旅程宿主记录（1:1；best-effort 不阻塞签到，瞬时失败补一次重试）。
// 重试仍失败时旅程缺失 → 该受试者将不在回访名单，需运营按场次漏单核对（无自动补偿任务，R-FOL-04）。
func (s *SurveyService) ensureJourneyBestEffort(ctx context.Context, subjectId uint32, act *service.ActivityContext) {
	// 首次尝试（EnsureSubjectRecordCreated 内部幂等：subject_id 已有 journey 行则跳过）
	if err := s.followUpService.EnsureSubjectRecordCreated(ctx, subjectId, act.Id, act.TenantId); err == nil {
		return
	}
	// 首次失败：瞬时故障（DB 抖动/约束竞态）可能性大，补一次重试
	if err := s.followUpService.EnsureSubjectRecordCreated(ctx, subjectId, act.Id, act.TenantId); err != nil {
		// 重试仍失败：明确失败后果，便于运营漏单核对（不阻塞签到，签到已成功）
		s.log.Errorf("创建旅程宿主记录重试仍失败 subjectId=%d activityId=%d: %s（不阻塞签到；该受试者将缺失于回访名单，需漏单核对）",
			subjectId, act.Id, err.Error())
	}
}

// Consent CQUE-03 知情同意留痕(幂等:已同意 no-op,保留首次同意时间)。
func (s *SurveyService) Consent(ctx context.Context, req *mobileV1.ConsentRequest) (*mobileV1.ConsentResponse, error) {
	s.log.Infof("【survey-Consent】请求=%s", req.String())
	// 入口校验:subjectId 必填
	if req == nil || req.GetSubjectId() == 0 {
		return nil, mobileV1.ErrorBadRequest("invalid parameter")
	}
	// agreed 必须 true(agreed=false→400 不写库)
	if !req.GetAgreed() {
		return nil, mobileV1.ErrorBadRequest("agreed must be true")
	}
	// 校验 policyVersion 格式
	if err := validatePolicyVersion(req.GetPolicyVersion()); err != nil {
		return nil, err
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}
	// 限流(consent 20/min/user)
	if ok, retry, _ := s.rlConsent.allow(ctx, rlKey("consent", operator.UserId)); !ok {
		return nil, tooManyRequests("consent", retry)
	}
	ctx = s.withViewer(ctx)
	// 归属校验(本人)
	subject, err := s.assertSubjectOwned(ctx, req.GetSubjectId(), operator.UserId)
	if err != nil {
		return nil, err
	}
	// 幂等写同意(已同意 no-op,保留首次同意时间)
	if err := s.subjectRepo.SetConsent(ctx, subject.ID, req.GetPolicyVersion()); err != nil {
		return nil, err
	}
	// 同意已后置到答卷之后,去向不再固定为 survey,改按答卷计分结果下发权威去向
	return &mobileV1.ConsentResponse{Next: s.resolveConsentNext(ctx, subject)}, nil
}

// resolveConsentNext 解析同意后的权威去向(good=筛查完成页 / doctor=移步检测室页)。
// 取答卷落库的 next_route(计分结果快照);查不到答卷或字段为空则兜底 good,与 mapNextRoute(nil) 同口径。
func (s *SurveyService) resolveConsentNext(ctx context.Context, subject *ent.Subject) string {
	// 活动未配置问卷:无评分不做分流判定,统一走检测路径(owner 决策,计划 203834)
	if subject.QuestionnaireID == 0 {
		return "doctor"
	}
	// 同意在提交之后发生,正常路径必有答卷;异常路径(未提交先同意)兜底 good 不报错
	answer, err := s.subjectAnswerRepo.GetBySubjectAndQuestionnaire(ctx, subject.ID, subject.QuestionnaireID)
	if err != nil || answer == nil || answer.NextRoute == nil || *answer.NextRoute == "" {
		// 记录以便排查(不阻断同意留痕,同意本身已成功写库)
		s.log.Infof("consent next 兜底 good: subjectId=%d err=%v", subject.ID, err)
		return "good"
	}
	return *answer.NextRoute
}

// GetQuestionnaire CQUE-04 拉取已发布问卷快照(脱敏:剥离 option.score + config.scoring)。
func (s *SurveyService) GetQuestionnaire(ctx context.Context, req *mobileV1.GetSurveyQuestionnaireRequest) (*mobileV1.SurveyQuestionnaireSnapshot, error) {
	s.log.Infof("【survey-GetQuestionnaire】请求=%s", req.String())
	// 入口校验:questionnaireId 必填
	if req == nil || req.GetQuestionnaireId() == 0 {
		return nil, mobileV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}
	// 限流(只读 60/min/user)
	if ok, retry, _ := s.rlReadOnly.allow(ctx, rlKey("questionnaire", operator.UserId)); !ok {
		return nil, tooManyRequests("get-questionnaire", retry)
	}
	ctx = s.withViewer(ctx)
	// 状态机守卫:仅校验签到归属。知情同意已后置到提交答卷之后(R3 流程改造),此处不再拦截未同意
	subject, err := s.assertSubjectOwned(ctx, req.GetSubjectId(), operator.UserId)
	if err != nil {
		return nil, err
	}
	// 活动未配置问卷:显式 412(早于下方 mismatch 判定,避免误报为越权 403)
	if subject.QuestionnaireID == 0 {
		return nil, mobileV1.ErrorPreconditionFailed("本活动未配置问卷")
	}
	// 越权守卫:path 问卷须与签到绑定一致(B4)
	if subject.QuestionnaireID != req.GetQuestionnaireId() {
		return nil, mobileV1.ErrorForbidden("questionnaire mismatch")
	}
	// 取问卷 + 状态判定(DRAFT→412)
	q, err := s.loadPublishedQuestionnaire(ctx, req.GetQuestionnaireId())
	if err != nil {
		return nil, err
	}
	// 快照:items 一次查 + problems 一次 IN(防 N+1,F3)
	return s.buildSnapshotFromDB(ctx, q)
}

// SubmitAnswers CQUE-06 提交答卷:限流先于 dedup,主体走 submitPipeline。
func (s *SurveyService) SubmitAnswers(ctx context.Context, req *mobileV1.SubmitAnswersRequest) (*mobileV1.SurveyResult, error) {
	s.log.Infof("【survey-SubmitAnswers】请求=%s", req.String())
	// 入口校验:questionnaireId 必填
	if req == nil || req.GetQuestionnaireId() == 0 {
		return nil, mobileV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}
	// 限流(submit 10/min/user,B7)先于 dedup
	if ok, retry, _ := s.rlSubmit.allow(ctx, rlKey("answers", operator.UserId)); !ok {
		return nil, tooManyRequests("submit-answers", retry)
	}
	return s.submitPipeline(ctx, req, operator.UserId)
}

// submitPipeline 幂等键校验→归属/越权→重复答卷拦截→dedup→finishSubmit。
func (s *SurveyService) submitPipeline(ctx context.Context, req *mobileV1.SubmitAnswersRequest, userID uint32) (*mobileV1.SurveyResult, error) {
	// 幂等键(header X-Client-Request-Id 为准,body 冗余 fallback)
	clientReqID := extractClientRequestID(ctx, req.GetClientRequestId())
	if err := validateClientRequestID(clientReqID); err != nil {
		return nil, err
	}
	ctx = s.withViewer(ctx)
	// 归属 + path 问卷一致性(B4)
	subject, err := s.assertSubjectOwned(ctx, req.GetSubjectId(), userID)
	if err != nil {
		// 非 4xx(DB 异常等)记录上下文,便于定位 5xx 根因(曾因透传无日志难以排查)
		if !mobileV1.IsForbidden(err) {
			s.log.Errorf("【survey-SubmitAnswers】assert subject failed subjectId=%d userID=%d clientReqID=%s: %s", req.GetSubjectId(), userID, clientReqID, err.Error())
		}
		return nil, err
	}
	// 活动未配置问卷:无卷可答,显式 412(早于 mismatch 判定,避免误报越权)
	if subject.QuestionnaireID == 0 {
		return nil, mobileV1.ErrorPreconditionFailed("本活动未配置问卷")
	}
	if subject.QuestionnaireID != req.GetQuestionnaireId() {
		return nil, mobileV1.ErrorForbidden("questionnaire mismatch")
	}
	// 重复答卷拦截(CQUE-08):已有答卷→409(前端转 GetResult)
	existing, err := s.subjectAnswerRepo.GetBySubjectAndQuestionnaire(ctx, subject.ID, req.GetQuestionnaireId())
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, mobileV1.ErrorConflict("您已完成本次筛查")
	}
	// dedup(SETNX,并发重试命中首次结果)
	dedupKey := "survey:dedup:" + uintToStr(userID) + ":" + clientReqID
	if ok, _ := s.dedup.acquire(ctx, dedupKey); !ok {
		return nil, mobileV1.ErrorConflict("请求正在处理")
	}
	return s.finishSubmit(ctx, req, subject, clientReqID, dedupKey)
}

// finishSubmit 校验快照→计分→落库→D-06。4xx 释放 dedup;计分异常不丢答卷(B1)。
func (s *SurveyService) finishSubmit(ctx context.Context, req *mobileV1.SubmitAnswersRequest, subject *ent.Subject, clientReqID, dedupKey string) (*mobileV1.SurveyResult, error) {
	// 取问卷 + 可用性(软禁用/DRAFT→412,释放 dedup)
	q, err := s.questionnaireRepo.GetOne(ctx, req.GetQuestionnaireId())
	if err != nil {
		s.dedup.release(ctx, dedupKey)
		// 区分 NotFound(业务 4xx)与 DB 异常(系统 5xx):前者降级为用户视角"问卷不可用",后者保留 500 透传
		var ke *kerrors.Error
		if errors.As(err, &ke) && ke.Code == 404 {
			return nil, mobileV1.ErrorNotFound("问卷不存在或不可用")
		}
		// DB 异常记录上下文,便于定位(根因排查:曾因错误降级为 404 掩盖真实 5xx)
		s.log.Errorf("【survey-SubmitAnswers】get questionnaire failed subjectId=%d qid=%d clientReqID=%s: %s", subject.ID, req.GetQuestionnaireId(), clientReqID, err.Error())
		return nil, mobileV1.ErrorInternalServerError("问卷查询失败,请稍后重试")
	}
	if !derefBool(q.IsEnabled) || string(q.Status) == "DRAFT" {
		s.dedup.release(ctx, dedupKey)
		return nil, mobileV1.ErrorPreconditionFailed("问卷不可用")
	}
	// struct_version 一致性(在途作答 vs 编辑竞态)
	if q.StructVersion != req.GetStructVersion() {
		s.dedup.release(ctx, dedupKey)
		return nil, mobileV1.ErrorConflict("问卷已更新,请刷新重新作答")
	}
	return s.scoreAndPersist(ctx, req, subject, q, clientReqID, dedupKey)
}

// scoreAndPersist 快照校验→计分→落库→D-06(finishSubmit 后半,拆出守 ≤20 行)。
func (s *SurveyService) scoreAndPersist(ctx context.Context, req *mobileV1.SubmitAnswersRequest, subject *ent.Subject, q *ent.Questionnaire, clientReqID, dedupKey string) (*mobileV1.SurveyResult, error) {
	// 快照(原始 config,含 scoring,供计分)
	items, probMap, err := s.loadRawSnapshot(ctx, q.ID)
	if err != nil {
		s.dedup.release(ctx, dedupKey)
		// 快照查询失败多为 DB 异常,记录上下文便于定位 5xx 根因
		s.log.Errorf("【survey-SubmitAnswers】load snapshot failed qid=%d structVersion=%d clientReqID=%s: %s", q.ID, q.StructVersion, clientReqID, err.Error())
		return nil, err
	}
	// 服务端兜底校验(必答/membership/选择数/payload)
	if err := validateAnswersServerSide(items, probMap, req.GetAnswers()); err != nil {
		s.dedup.release(ctx, dedupKey)
		return nil, err
	}
	// 计分(异常兜底 totalScore=0/nil→route=good,不抛 500,B1/RR-S01)
	total, lv := s.scoreAndRouteSafe(q.ScoringRules, buildScoreInputs(items, probMap, indexAnswers(req.GetAnswers())))
	// 落库(终态;唯一冲突→409)
	answer, err := s.persistAnswer(ctx, subject, q, req, probMap, total, lv, clientReqID)
	if err != nil {
		s.dedup.release(ctx, dedupKey)
		return nil, err
	}
	// D-06 best-effort(主事务后,不回滚答卷,RR-D01)
	s.markQuestionnaireUsedBestEffort(ctx, q.ID)
	return toSurveyResult(answer), nil
}

// GetResult CQUE-08 结果查询(已提交→返历史结果;未提交→{submitted:false})。
func (s *SurveyService) GetResult(ctx context.Context, req *mobileV1.GetResultRequest) (*mobileV1.SurveyResult, error) {
	s.log.Infof("【survey-GetResult】请求=%s", req.String())
	// 入口校验:subjectId 必填
	if req == nil || req.GetSubjectId() == 0 {
		return nil, mobileV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}
	// 限流(只读 60/min/user)
	if ok, retry, _ := s.rlReadOnly.allow(ctx, rlKey("result", operator.UserId)); !ok {
		return nil, tooManyRequests("get-result", retry)
	}
	ctx = s.withViewer(ctx)
	// 归属校验(本人)
	subject, err := s.assertSubjectOwned(ctx, req.GetSubjectId(), operator.UserId)
	if err != nil {
		return nil, err
	}
	// 活动未配置问卷:不存在答卷,直接返回未提交态(不查库,语义显式)
	if subject.QuestionnaireID == 0 {
		return &mobileV1.SurveyResult{Submitted: false}, nil
	}
	// 查答卷(subject 在 check-in 绑定唯一 questionnaire_id)
	answer, err := s.subjectAnswerRepo.GetBySubjectAndQuestionnaire(ctx, subject.ID, subject.QuestionnaireID)
	if err != nil {
		return nil, err
	}
	// 未提交→submitted:false(前端引导继续作答)
	if answer == nil {
		return &mobileV1.SurveyResult{Submitted: false}, nil
	}
	return toSurveyResult(answer), nil
}

// ========== snapshot 与归属 helpers（0011，0012 复用） ==========

// assertSubjectOwned 取签到记录 + 归属校验(本人)。GetByID 未命中→404，非本人→403。
func (s *SurveyService) assertSubjectOwned(ctx context.Context, subjectID, userID uint32) (*ent.Subject, error) {
	subject, err := s.subjectRepo.GetByID(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	// 行级隔离:受试者必须属于当前微信用户(RR-V02)
	if subject.WechatUserID != userID {
		return nil, mobileV1.ErrorForbidden("subject not belong to current user")
	}
	return subject, nil
}

// buildSnapshotFromDB 拉 items + problems(一次 IN)组装脱敏快照(防 N+1,F3)。
func (s *SurveyService) buildSnapshotFromDB(ctx context.Context, q *ent.Questionnaire) (*mobileV1.SurveyQuestionnaireSnapshot, error) {
	// 按问卷取有序挂载(一次查)
	items, err := s.questionnaireItemRepo.ListByQuestionnaireID(ctx, q.ID)
	if err != nil {
		return nil, err
	}
	// 一次 IN 查 problems(防 N+1,F3/RR-F01)
	probs, err := s.problemRepo.GetByIDs(ctx, collectProblemIDs(items))
	if err != nil {
		return nil, err
	}
	return buildSnapshot(q, items, indexProblems(probs)), nil
}

// buildSnapshot 组装脱敏快照(纯函数,便于复用/测试)。
func buildSnapshot(q *ent.Questionnaire, items []*questionnaireV1.QuestionnaireItem, probMap map[uint32]*questionnaireV1.Problem) *mobileV1.SurveyQuestionnaireSnapshot {
	out := &mobileV1.SurveyQuestionnaireSnapshot{
		QuestionnaireId: q.ID,
		StructVersion:   q.StructVersion,
		Name:            q.Name,
		Items:           make([]*mobileV1.SurveyItem, 0, len(items)),
	}
	// 逐题组装(override 优先 + 脱敏)
	for _, it := range items {
		out.Items = append(out.Items, buildSurveyItem(it, probMap[it.GetProblemId()]))
	}
	return out
}

// buildSurveyItem 单题脱敏:title override 优先;options 剥离 score;config 剥离 scoring。
func buildSurveyItem(it *questionnaireV1.QuestionnaireItem, p *questionnaireV1.Problem) *mobileV1.SurveyItem {
	// 题目被删的边界(理论不应发生,QUE 锚定保护)
	if p == nil {
		return &mobileV1.SurveyItem{ItemId: it.GetId(), ProblemId: it.GetProblemId(), SortOrder: it.GetSortOrder(), Required: it.GetRequired()}
	}
	// title:override_title 优先,缺省回退 problem.title
	title := p.GetTitle()
	if it.GetOverrideTitle() != "" {
		title = it.GetOverrideTitle()
	}
	return &mobileV1.SurveyItem{
		ItemId:       it.GetId(),
		ProblemId:    it.GetProblemId(),
		SortOrder:    it.GetSortOrder(),
		Required:     it.GetRequired(),
		Title:        title,
		QuestionType: p.GetQuestionType().String(),
		Options:      desensitizeOptions(p.GetOptions()),
		Config:       desensitizeConfig(p.GetConfig()),
	}
}

// desensitizeOptions 选项脱敏:输出 [{label,value}],剥离 score(计分内部字段)。
func desensitizeOptions(opts []*questionnaireV1.ProblemOption) string {
	type pair struct {
		Label string `json:"label"`
		Value string `json:"value"`
	}
	out := make([]pair, 0, len(opts))
	for _, o := range opts {
		out = append(out, pair{Label: o.GetLabel(), Value: o.GetValue()})
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// desensitizeConfig 配置脱敏:剥离 scoring 段(weight/multiSelectAgg 不外泄);保留 minSelect/maxSelect 等 UI 键。
func desensitizeConfig(cfg string) string {
	if cfg == "" {
		return ""
	}
	// 解析失败原样返回(前端兜底)
	var m map[string]any
	if err := json.Unmarshal([]byte(cfg), &m); err != nil {
		return cfg
	}
	delete(m, "scoring")
	b, _ := json.Marshal(m)
	return string(b)
}

// collectProblemIDs 从 items 收集 problem_id 列表(供 GetByIDs 一次 IN 查询)。
func collectProblemIDs(items []*questionnaireV1.QuestionnaireItem) []uint32 {
	ids := make([]uint32, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.GetProblemId())
	}
	return ids
}

// indexProblems 把 problem 列表建 id→problem 映射(内存绑定,防 N+1)。
func indexProblems(probs []*questionnaireV1.Problem) map[uint32]*questionnaireV1.Problem {
	m := make(map[uint32]*questionnaireV1.Problem, len(probs))
	for _, p := range probs {
		m[p.GetId()] = p
	}
	return m
}

// ========== 0012 提交答卷 helpers ==========

// loadRawSnapshot 取 items + problems(一次 IN),返回原始 DTO(含 scoring,供计分校验)。
func (s *SurveyService) loadRawSnapshot(ctx context.Context, qID uint32) ([]*questionnaireV1.QuestionnaireItem, map[uint32]*questionnaireV1.Problem, error) {
	// items 一次查
	items, err := s.questionnaireItemRepo.ListByQuestionnaireID(ctx, qID)
	if err != nil {
		return nil, nil, err
	}
	// problems 一次 IN(防 N+1)
	probs, err := s.problemRepo.GetByIDs(ctx, collectProblemIDs(items))
	if err != nil {
		return nil, nil, err
	}
	return items, indexProblems(probs), nil
}

// indexAnswers 把 answers 建 itemId→answer 映射(计分输入组装用)。
func indexAnswers(answers []*mobileV1.SurveyAnswer) map[uint32]*mobileV1.SurveyAnswer {
	m := make(map[uint32]*mobileV1.SurveyAnswer, len(answers))
	for _, a := range answers {
		m[a.GetItemId()] = a
	}
	return m
}

// validateAnswersServerSide 服务端兜底校验:payload 大小 + 逐题(必答/membership/选择数)。
func validateAnswersServerSide(items []*questionnaireV1.QuestionnaireItem, probMap map[uint32]*questionnaireV1.Problem, answers []*mobileV1.SurveyAnswer) error {
	// payload 大小(≤256KB,防超长攻击)
	if b, err := json.Marshal(answers); err == nil && len(b) > 0 {
		if err := validatePayloadSize(b); err != nil {
			return err
		}
	}
	// 答题按 itemId 索引(避免内层循环)
	ansMap := indexAnswers(answers)
	// 逐题校验(必答有答 + membership + 选择数)
	for _, it := range items {
		p := probMap[it.GetProblemId()]
		if p == nil {
			continue
		}
		if !validateOneItem(it.GetRequired(), p, ansMap[it.GetId()]) {
			return mobileV1.ErrorBadRequest("答题不完整或非法(itemId=%d)", it.GetId())
		}
	}
	return nil
}

// validateOneItem 单题校验:必答有答 + SINGLE/MULTIPLE membership + 多选数量(TEXT/COMPOSITE 仅必答非空,F8)。
func validateOneItem(required bool, p *questionnaireV1.Problem, ans *mobileV1.SurveyAnswer) bool {
	// 必答须有答
	if required && (ans == nil || ans.GetValue() == "") {
		return false
	}
	// 非必答未答→放行
	if ans == nil || ans.GetValue() == "" {
		return true
	}
	// 按题型 membership(TEXT/COMPOSITE 本期仅必答非空,fields[] 无 required 元数据)
	switch p.GetQuestionType().String() {
	case "SINGLE":
		return validateSingleAnswer(ans.GetValue(), p.GetOptions())
	case "MULTIPLE":
		return validateMultipleAnswer(ans.GetValue(), p.GetOptions(), p.GetConfig())
	}
	return true
}

// validateSingleAnswer 单选 membership 校验(value 须在选项 value 集合内)。
func validateSingleAnswer(valueJSON string, opts []*questionnaireV1.ProblemOption) bool {
	var v string
	if err := json.Unmarshal([]byte(valueJSON), &v); err != nil {
		return false
	}
	return valueInOptions(v, toOptionScores(opts))
}

// validateMultipleAnswer 多选 membership + 数量区间校验。
func validateMultipleAnswer(valueJSON string, opts []*questionnaireV1.ProblemOption, configJSON string) bool {
	var vs []string
	if err := json.Unmarshal([]byte(valueJSON), &vs); err != nil {
		return false
	}
	// 数量(config.minSelect/maxSelect,QUE 不解析,缺失则不限)
	minSel, maxSel := parseSelectRange(configJSON)
	if !multiSelectCountOK(len(vs), minSel, maxSel) {
		return false
	}
	// 每个选中值须在选项内
	for _, v := range vs {
		if !valueInOptions(v, toOptionScores(opts)) {
			return false
		}
	}
	return true
}

// toOptionScores ProblemOption → optionScore(Score int32→int64 防 0005 溢出)。
func toOptionScores(opts []*questionnaireV1.ProblemOption) []optionScore {
	out := make([]optionScore, 0, len(opts))
	for _, o := range opts {
		out = append(out, optionScore{Value: o.GetValue(), Score: int64(o.GetScore())})
	}
	return out
}

// parseSelectRange 从 config 读 minSelect/maxSelect(QUE 不解析,缺失则 0/0=不限)。
func parseSelectRange(configJSON string) (min, max int) {
	var cfg struct {
		MinSelect int `json:"minSelect"`
		MaxSelect int `json:"maxSelect"`
	}
	_ = json.Unmarshal([]byte(configJSON), &cfg)
	return cfg.MinSelect, cfg.MaxSelect
}

// buildScoreInputs 从原始 config(含 scoring)+ answers 组装计分输入。
func buildScoreInputs(items []*questionnaireV1.QuestionnaireItem, probMap map[uint32]*questionnaireV1.Problem, answerMap map[uint32]*mobileV1.SurveyAnswer) []scoreInput {
	inputs := make([]scoreInput, 0, len(items))
	for _, it := range items {
		// problem 缺失跳过(锚定保护)
		p := probMap[it.GetProblemId()]
		if p == nil {
			continue
		}
		sc := mergeScoring(p.GetConfig(), it.GetOverrideConfig())
		// 非计分题(enabled=false 或 TEXT/IMAGE/COMPOSITE)跳过
		if !sc.Enabled {
			continue
		}
		val := ""
		if a := answerMap[it.GetId()]; a != nil {
			val = a.GetValue()
		}
		inputs = append(inputs, scoreInput{Scoring: sc, Options: toOptionScores(p.GetOptions()), Type: p.GetQuestionType().String(), Answer: val})
	}
	return inputs
}

// mergeScoring 合并 problem.config.scoring ← item.override_config.scoring(仅 weight/multiSelectAgg 可覆盖)。
func mergeScoring(config, override string) problemScoring {
	sc := parseScoring(config)
	ov := parseScoring(override)
	// C 端自合并(QUE admin 端 override 只存不合并,F2 注)
	if ov.Weight != 0 {
		sc.Weight = ov.Weight
	}
	if ov.MultiSelectAgg != "" {
		sc.MultiSelectAgg = ov.MultiSelectAgg
	}
	return sc
}

// parseScoring 从 config JSON 读 scoring 段(缺失返零值 problemScoring)。
func parseScoring(configJSON string) problemScoring {
	if configJSON == "" {
		return problemScoring{}
	}
	var cfg struct {
		Scoring *problemScoring `json:"scoring"`
	}
	if err := json.Unmarshal([]byte(configJSON), &cfg); err != nil || cfg.Scoring == nil {
		return problemScoring{}
	}
	return *cfg.Scoring
}

// scoreAndRouteSafe 计分 + level 匹配 + 防御性兜底(B1/B2/B8):异常不抛 500,返 (0,nil)→route=good。
func (s *SurveyService) scoreAndRouteSafe(rulesJSON *string, inputs []scoreInput) (int64, *scoringLevel) {
	// 解析问卷级 scoring_rules(缺失/解析失败→计分禁用兜底)
	var rules scoringRules
	if rulesJSON == nil || *rulesJSON == "" {
		s.log.Errorf("scoring_rules missing, fallback totalScore=0/route=good")
		return 0, nil
	}
	if err := json.Unmarshal([]byte(*rulesJSON), &rules); err != nil {
		s.log.Errorf("scoring_rules parse failed, fallback: %v", err)
		return 0, nil
	}
	// 计分禁用→0/nil(route=good via mapNextRoute)
	if !rules.Enabled {
		return 0, nil
	}
	// 计分 + level 匹配
	total := computeTotalScore(inputs)
	lv := matchLevel(rules.Levels, total)
	if lv == nil {
		// 落空(仅异常路径,levels 应连续从 0)→告警,route 兜底 good
		s.log.Errorf("level match miss, totalScore=%d fallback route=good", total)
	}
	return total, lv
}

// persistAnswer 落库终态答卷(唯一冲突→409,其他错误→500)。
func (s *SurveyService) persistAnswer(ctx context.Context, subject *ent.Subject, q *ent.Questionnaire, req *mobileV1.SubmitAnswersRequest, probMap map[uint32]*questionnaireV1.Problem, total int64, lv *scoringLevel, clientReqID string) (*ent.SubjectAnswer, error) {
	var created *ent.SubjectAnswer
	// 答卷落库与旅程状态埋点同事务(SR-2,计划 220945 任务 0005):任一失败整体回滚,不破坏答卷幂等语义
	err := data.WithTx(ctx, s.subjectAnswerRepo.Client().Client(), func(tx *ent.Tx) error {
		var werr error
		// 终态答卷 INSERT once
		created, werr = s.subjectAnswerRepo.CreateInTx(ctx, tx, buildAnswerEntity(subject, q, req, probMap, total, lv, clientReqID))
		if werr != nil {
			return werr
		}
		// 状态埋点:已登记→已填问卷(条件推进 max 语义,乱序/重复天然幂等,SR-5)
		_, werr = s.subjectRepo.AdvanceJourneyInTx(ctx, tx, subject.ID, entsubject.JourneyStatusSurveyed)
		return werr
	})
	if err != nil {
		// (subject_id,questionnaire_id) 唯一冲突→重复答卷 409
		if ent.IsConstraintError(err) {
			return nil, mobileV1.ErrorConflict("您已完成本次筛查")
		}
		// 落库失败记录完整上下文(subjectId/qid/clientReqID/堆栈),便于定位 5xx 根因
		s.log.Errorf("【survey-SubmitAnswers】persist answer failed subjectId=%d qid=%d clientReqID=%s: %s", subject.ID, q.ID, clientReqID, err.Error())
		return nil, mobileV1.ErrorInternalServerError("submit failed")
	}
	return created, nil
}

// buildAnswerEntity 组装终态答卷实体(tenant_id/冗余字段取自 subject,字段多故独立函数)。
func buildAnswerEntity(subject *ent.Subject, q *ent.Questionnaire, req *mobileV1.SubmitAnswersRequest, probMap map[uint32]*questionnaireV1.Problem, total int64, lv *scoringLevel, clientReqID string) *ent.SubjectAnswer {
	// payload + scoring_rules 快照
	payload := buildAnswersPayload(req.GetAnswers(), probMap)
	snapshot := ""
	if q.ScoringRules != nil {
		snapshot = *q.ScoringRules
	}
	// level 字段(lv=nil 兜底空 + route=good)
	code, name, advice, route := "", "", "", mapNextRoute(nil)
	if lv != nil {
		code, name, advice, route = lv.Code, lv.Name, lv.Advice, mapNextRoute(lv)
	}
	return &ent.SubjectAnswer{
		SubjectID:            subject.ID,
		ActivityID:           subject.ActivityID,
		ActivityCode:         &subject.ActivityCode,
		QuestionnaireID:      req.GetQuestionnaireId(),
		TenantID:             subject.TenantID,
		StructVersion:        req.GetStructVersion(),
		AnswersPayload:       &payload,
		ScoringRulesSnapshot: &snapshot,
		TotalScore:           total,
		LevelCode:            &code,
		LevelName:            &name,
		Advice:               &advice,
		NextRoute:            &route,
		ClientRequestID:      &clientReqID,
	}
}

// buildAnswersPayload 组装 answers_payload jsonb:[{itemId,problemId,questionType,value}]。
func buildAnswersPayload(answers []*mobileV1.SurveyAnswer, probMap map[uint32]*questionnaireV1.Problem) string {
	type row struct {
		ItemID       uint32 `json:"itemId"`
		ProblemID    uint32 `json:"problemId"`
		QuestionType string `json:"questionType"`
		Value        string `json:"value"`
	}
	out := make([]row, 0, len(answers))
	for _, a := range answers {
		// 题型冗余(便于历史复算)
		qt := ""
		if p := probMap[a.GetProblemId()]; p != nil {
			qt = p.GetQuestionType().String()
		}
		out = append(out, row{ItemID: a.GetItemId(), ProblemID: a.GetProblemId(), QuestionType: qt, Value: a.GetValue()})
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// toSurveyResult 答卷实体 → SurveyResult(created_at 即 submittedAt,RFC3339)。
func toSurveyResult(a *ent.SubjectAnswer) *mobileV1.SurveyResult {
	res := &mobileV1.SurveyResult{Submitted: true, TotalScore: a.TotalScore}
	// level 字段解指针
	if a.LevelCode != nil {
		res.LevelCode = *a.LevelCode
	}
	if a.LevelName != nil {
		res.LevelName = *a.LevelName
	}
	if a.Advice != nil {
		res.Advice = *a.Advice
	}
	if a.NextRoute != nil {
		res.NextRoute = *a.NextRoute
	}
	// submittedAt(RFC3339,空串=未提交;此处已提交)
	// nil 防御:created_at 为 NULL(mixin.TimeAt 无 Default/Hook + DB 无默认值)时 CreatedAt 为 nil,直接 IsZero 会 panic
	if a.CreatedAt != nil && !a.CreatedAt.IsZero() {
		res.SubmittedAt = a.CreatedAt.Format("2006-01-02T15:04:05Z07:00")
	}
	return res
}

// extractClientRequestID 取幂等键(header X-Client-Request-Id 为准,body 冗余 fallback)。
func extractClientRequestID(ctx context.Context, bodyID string) string {
	// header 优先(权威幂等键)
	if tr, ok := transport.FromServerContext(ctx); ok {
		if h := tr.RequestHeader().Get("X-Client-Request-Id"); h != "" {
			return h
		}
	}
	// body 冗余 fallback
	return strings.TrimSpace(bodyID)
}

// uintToStr uint32→string(dedupKey/错误信息用)。
func uintToStr(v uint32) string { return fmt.Sprintf("%d", v) }
