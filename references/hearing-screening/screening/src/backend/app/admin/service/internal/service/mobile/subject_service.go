// Package mobile 提供 C 端小程序的 mobile-server 服务实现。
// subject_service.go 实现受试者记录与报告查询服务。
package mobile

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	mobileV1 "go-wind-admin/api/gen/go/mobile/service/v1"
	questionnaireV1 "go-wind-admin/api/gen/go/questionnaire/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/service"
	entactivity "go-wind-admin/app/admin/service/internal/data/ent/actactivity"
	entproblem "go-wind-admin/app/admin/service/internal/data/ent/problem"
	entqitem "go-wind-admin/app/admin/service/internal/data/ent/questionnaireitem"
	entsubject "go-wind-admin/app/admin/service/internal/data/ent/subject"
	entanswer "go-wind-admin/app/admin/service/internal/data/ent/subjectanswer"
	"go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/middleware/auth"
)

// SubjectService 受试者记录与报告查询服务。
// 提供筛查记录列表（ListMyRecords）和报告详情（GetReport）两个端点。
type SubjectService struct {
	mobileV1.UnimplementedMobileSubjectServer // Kratos 注册接口
	log               *log.Helper
	subjectRepo       *data.SubjectRepo
	subjectAnswerRepo *data.SubjectAnswerRepo
	activityRepo      *data.ActivityRepo
	problemRepo       *data.ProblemRepo
	qiRepo            *data.QuestionnaireItemRepo
	folService        *service.FollowUpService // FOL 聚合读契约（分流后旅程展示，RPT-R55/计划 055937）
}

// NewSubjectService 创建 SubjectService 实例。
// 注入所需的 repo（只读查询场景，通过 repo.Client() 访问 Ent 客户端）。
func NewSubjectService(
	ctx *bootstrap.Context,
	subjectRepo *data.SubjectRepo,
	subjectAnswerRepo *data.SubjectAnswerRepo,
	activityRepo *data.ActivityRepo,
	problemRepo *data.ProblemRepo,
	qiRepo *data.QuestionnaireItemRepo,
	folService *service.FollowUpService,
) *SubjectService {
	return &SubjectService{
		log:               ctx.NewLoggerHelper("subject/service/mobile-service"),
		subjectRepo:       subjectRepo,
		subjectAnswerRepo: subjectAnswerRepo,
		activityRepo:      activityRepo,
		problemRepo:       problemRepo,
		qiRepo:            qiRepo,
		folService:        folService,
	}
}

// withViewer 注入 SystemViewer 上下文，绕过 TenantPrivacy 策略。
func (s *SubjectService) withViewer(ctx context.Context) context.Context {
	return viewer.NewSystemViewerContext(ctx)
}

// entClient 获取底层 Ent 客户端（用于直接查询）。
func (s *SubjectService) entClient() *ent.Client {
	return s.subjectRepo.Client().Client()
}

// ListMyRecords 查询当前受试者的筛查记录列表。
func (s *SubjectService) ListMyRecords(
	ctx context.Context,
	req *mobileV1.ListMyRecordsRequest,
) (*mobileV1.ListMyRecordsResponse, error) {
	// 入口日志
	s.log.Infof("【subject-ListMyRecords】请求=%s", req.String())

	// 参数校验：limit 默认 20 上限 50
	limit := int(clampLimit(req.GetLimit()))

	// 提取当前用户身份（JWT 中 UserId 即为 wechat_user_id）
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}
	userID := operator.GetUserId()

	// 注入 SystemViewer
	ctx = s.withViewer(ctx)
	client := s.entClient()

	// Step 1: 查询当前用户的受试记录（过滤软删除）
	subjects, err := client.Subject.Query().
		Where(
			entsubject.WechatUserIDEQ(userID),
			entsubject.DeletedAtIsNil(),
		).
		Order(ent.Desc(entsubject.FieldCreatedAt)).
		Limit(limit).
		All(ctx)
	if err != nil {
		s.log.Errorf("【subject-ListMyRecords】查询 subjects 失败: %v", err)
		return nil, mobileV1.ErrorInternalServerError("query subjects failed")
	}

	// Step 2: 批量查询关联活动（防 N+1）
	activityMap := s.batchLoadActivities(ctx, subjects)

	// Step 3: 批量查询关联答卷（防 N+1）
	answerMap := s.batchLoadAnswers(ctx, subjects)

	// Step 3.5: 批量取分流后旅程聚合状态（FOL 表一次 IN，v1.2 RPT-R55）
	aggMap := s.batchLoadAggregatedJourney(ctx, subjects)

	// Step 4: 组装响应
	records := make([]*mobileV1.SubjectRecord, 0, len(subjects))
	for _, subj := range subjects {
		record := s.assembleSubjectRecord(subj, activityMap, answerMap, aggMap)
		records = append(records, record)
	}

	return &mobileV1.ListMyRecordsResponse{
		Records: records,
	}, nil
}

// GetReport 查询某次筛查的完整报告详情。
func (s *SubjectService) GetReport(
	ctx context.Context,
	req *mobileV1.GetReportRequest,
) (*mobileV1.GetReportResponse, error) {
	// 入口日志
	s.log.Infof("【subject-GetReport】请求=%s", req.String())

	// 参数校验
	if req.GetSubjectId() == 0 {
		return nil, mobileV1.ErrorBadRequest("invalid subject_id")
	}

	// 提取当前用户身份
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, mobileV1.ErrorUnauthorized("missing operator")
	}
	userID := operator.GetUserId()

	// 注入 SystemViewer
	ctx = s.withViewer(ctx)
	client := s.entClient()

	// Step 1: 查询 subject + 归属校验
	subj, err := client.Subject.Query().
		Where(
			entsubject.IDEQ(req.GetSubjectId()),
			entsubject.DeletedAtIsNil(),
		).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, mobileV1.ErrorNotFound("subject not found")
		}
		s.log.Errorf("【subject-GetReport】查询 subject 失败: %v", err)
		return nil, mobileV1.ErrorInternalServerError("query subject failed")
	}
	// 归属校验：只能查看自己的报告
	if subj.WechatUserID != userID {
		return nil, mobileV1.ErrorForbidden("access denied")
	}

	// Step 2: 查询答卷
	answer, err := client.SubjectAnswer.Query().
		Where(entanswer.SubjectIDEQ(subj.ID)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, mobileV1.ErrorNotFound("no answer submitted")
		}
		s.log.Errorf("【subject-GetReport】查询 answer 失败: %v", err)
		return nil, mobileV1.ErrorInternalServerError("query answer failed")
	}

	// Step 3: 组装报告答案详情
	answers := s.assembleReportAnswers(ctx, answer)

	// Step 4: 加载筛查地点 + 活动信息
	screeningLoc, actName, actPlace, actAddr, actStart, actEnd := s.loadActivityInfo(ctx, subj)

	// Step 5: 旅程状态聚合覆盖（分流后显示 FOL 漏斗态，复用批量方法单元素集合，v1.2 RPT-R55）
	journeyStatus := string(subj.JourneyStatus)
	if st, ok := s.batchLoadAggregatedJourney(ctx, []*ent.Subject{subj})[subj.ID]; ok {
		journeyStatus = string(st)
	}

	// Step 6: 加载听力图曲线(无数据时为空数组,不报错)
	audiogramCurves := s.loadAudiogramCurves(ctx, subj.ID)

	// Step 7: 加载 OAE 摘要(无数据时 hasData=false)
	oaeSummary := s.loadOaeSummary(ctx, subj.ID)

	// Step 8: 计算听力损失分级(基于 audiogram 曲线,无数据时 hasData=false)
	hearingLossGrade := computeHearingLossGradeProto(audiogramCurves)

	// 组装响应
	// 创建时间（created_at 可能为 NULL 的旧数据）
	createdAt := ""
	if subj.CreatedAt != nil {
		createdAt = subj.CreatedAt.Format(time.RFC3339)
	}

	return &mobileV1.GetReportResponse{
		SubjectId:         subj.ID,
		SubjectNo:         subj.SubjectNo,
		ActivityName:      actName,
		ActivityPlaceName: actPlace,
		ActivityAddress:   actAddr,
		ActivityStartDate: actStart,
		ActivityEndDate:   actEnd,
		CreatedAt:         createdAt,
		JourneyStatus:     journeyStatus,
		LevelCode:         derefStr(answer.LevelCode),
		LevelName:         derefStr(answer.LevelName),
		TotalScore:        answer.TotalScore,
		Advice:            derefStr(answer.Advice),
		NextRoute:         derefStr(answer.NextRoute),
		Answers:           answers,
		ScreeningLocation: screeningLoc,
		AudiogramCurves:   audiogramCurves,
		OaeSummary:        oaeSummary,
		HearingLossGrade:  hearingLossGrade,
	}, nil
}

// ============ 内部辅助方法 ============

// clampLimit 将 limit 约束到 [1, 50]，默认 20。
func clampLimit(limit int32) int32 {
	if limit <= 0 {
		return 20
	}
	if limit > 50 {
		return 50
	}
	return limit
}

// batchLoadActivities 批量加载活动信息（防 N+1）。
func (s *SubjectService) batchLoadActivities(
	ctx context.Context,
	subjects []*ent.Subject,
) map[uint32]*ent.ActActivity {
	// 收集非空 activity_id
	idSet := make(map[uint32]struct{})
	for _, subj := range subjects {
		if subj.ActivityID != nil {
			idSet[*subj.ActivityID] = struct{}{}
		}
	}
	if len(idSet) == 0 {
		return make(map[uint32]*ent.ActActivity)
	}

	// 转切片
	ids := make([]uint32, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}

	// 批量查询（过滤已删除活动）
	client := s.entClient()
	activities, err := client.ActActivity.Query().
		Where(
			entactivity.IDIn(ids...),
			entactivity.DeletedTokenEQ(0),
		).
		All(ctx)
	if err != nil {
		s.log.Errorf("【subject-batchLoadActivities】查询失败: %v", err)
		return make(map[uint32]*ent.ActActivity)
	}

	// 组装 map
	result := make(map[uint32]*ent.ActActivity, len(activities))
	for _, act := range activities {
		result[act.ID] = act
	}
	return result
}

// batchLoadAnswers 批量加载答卷信息（防 N+1）。
func (s *SubjectService) batchLoadAnswers(
	ctx context.Context,
	subjects []*ent.Subject,
) map[uint32]*ent.SubjectAnswer {
	subjectIDs := make([]uint32, len(subjects))
	for i, subj := range subjects {
		subjectIDs[i] = subj.ID
	}

	client := s.entClient()
	answers, err := client.SubjectAnswer.Query().
		Where(entanswer.SubjectIDIn(subjectIDs...)).
		All(ctx)
	if err != nil {
		s.log.Errorf("【subject-batchLoadAnswers】查询失败: %v", err)
		return make(map[uint32]*ent.SubjectAnswer)
	}

	result := make(map[uint32]*ent.SubjectAnswer, len(answers))
	for _, ans := range answers {
		result[ans.SubjectID] = ans
	}
	return result
}

// batchLoadAggregatedJourney 批量取分流后旅程聚合状态（FOL 表一次 IN，RPT-R55；失败降级空 map 沿用 DAT 表状态）。
func (s *SubjectService) batchLoadAggregatedJourney(
	ctx context.Context,
	subjects []*ent.Subject,
) map[uint32]entsubject.JourneyStatus {
	// 依赖未注入（测试裸构造）或空集：空 map 整体回落 DAT 表状态
	if s.folService == nil || len(subjects) == 0 {
		return map[uint32]entsubject.JourneyStatus{}
	}
	// 收集页内 subject_ids（一次 IN，禁 N+1）
	ids := make([]uint32, 0, len(subjects))
	for _, subj := range subjects {
		ids = append(ids, subj.ID)
	}
	mapped, err := s.folService.MapAggregatedJourneyBySubjectIds(ctx, ids)
	if err != nil {
		// 聚合失败降级：不阻断列表/详情主流程（设计 §1 原则 7）
		s.log.Errorf("【subject-journeyAggregate】聚合读取失败: %v", err)
		return map[uint32]entsubject.JourneyStatus{}
	}
	return mapped
}

// assembleSubjectRecord 将 subject + activity + answer + 旅程聚合态组装为 SubjectRecord。
func (s *SubjectService) assembleSubjectRecord(
	subj *ent.Subject,
	activityMap map[uint32]*ent.ActActivity,
	answerMap map[uint32]*ent.SubjectAnswer,
	aggMap map[uint32]entsubject.JourneyStatus,
) *mobileV1.SubjectRecord {
	// 旅程状态：FOL 已分流则以漏斗态展示，否则沿用 DAT 表（RPT-R55）
	journeyStatus := string(subj.JourneyStatus)
	if st, ok := aggMap[subj.ID]; ok {
		journeyStatus = string(st)
	}
	record := &mobileV1.SubjectRecord{
		SubjectId:     subj.ID,
		SubjectNo:     subj.SubjectNo,
		ActivityCode:  subj.ActivityCode,
		JourneyStatus: journeyStatus,
	}
	// 创建时间（created_at 可能为 NULL 的旧数据）
	if subj.CreatedAt != nil {
		record.CreatedAt = subj.CreatedAt.Format(time.RFC3339)
	}

	// 填充活动信息
	if subj.ActivityID != nil {
		if act, ok := activityMap[*subj.ActivityID]; ok && act != nil {
			record.ActivityName = derefStr(act.Name)
			record.ActivityPlaceName = derefStr(act.PlaceName)
			record.ActivityAddress = derefStr(act.Address)
			if act.StartDate != nil {
				record.ActivityStartDate = act.StartDate.Format(time.RFC3339)
			}
			if act.EndDate != nil {
				record.ActivityEndDate = act.EndDate.Format(time.RFC3339)
			}
		}
	}

	// 填充答卷信息
	if ans, ok := answerMap[subj.ID]; ok && ans != nil {
		record.HasAnswer = true
		record.LevelCode = derefStr(ans.LevelCode)
		record.LevelName = derefStr(ans.LevelName)
		record.NextRoute = derefStr(ans.NextRoute)
	}

	return record
}

// assembleReportAnswers 组装报告答案详情列表。
func (s *SubjectService) assembleReportAnswers(
	ctx context.Context,
	answer *ent.SubjectAnswer,
) []*mobileV1.ReportAnswer {
	// answers_payload 为 nil → 返回空数组
	if answer.AnswersPayload == nil {
		return []*mobileV1.ReportAnswer{}
	}

	// 解析 JSON payload
	var payloadItems []struct {
		ItemID       uint32 `json:"itemId"`
		ProblemID    uint32 `json:"problemId"`
		QuestionType string `json:"questionType"`
		Value        string `json:"value"`
	}
	if err := json.Unmarshal([]byte(*answer.AnswersPayload), &payloadItems); err != nil {
		s.log.Errorf("【subject-assembleReportAnswers】解析 payload 失败: %v", err)
		return []*mobileV1.ReportAnswer{}
	}
	if len(payloadItems) == 0 {
		return []*mobileV1.ReportAnswer{}
	}

	// 批量查询题干
	problemIDs := s.extractProblemIDs(payloadItems)
	problemMap := s.batchLoadProblems(ctx, problemIDs)

	// 批量查询问卷条目（取 sort_order + override_title）
	itemMap := s.batchLoadQuestionnaireItems(ctx, answer.QuestionnaireID)

	// 组装 ReportAnswer 列表
	result := make([]*mobileV1.ReportAnswer, 0, len(payloadItems))
	for _, pi := range payloadItems {
		ra := s.buildReportAnswer(pi, problemMap, itemMap)
		result = append(result, ra)
	}
	return result
}

// extractProblemIDs 从 payload 中提取去重的 problem ID 列表。
func (s *SubjectService) extractProblemIDs(
	items []struct {
		ItemID       uint32 `json:"itemId"`
		ProblemID    uint32 `json:"problemId"`
		QuestionType string `json:"questionType"`
		Value        string `json:"value"`
	},
) []uint32 {
	idSet := make(map[uint32]struct{})
	for _, item := range items {
		idSet[item.ProblemID] = struct{}{}
	}
	ids := make([]uint32, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	return ids
}

// batchLoadProblems 批量加载题干信息。
func (s *SubjectService) batchLoadProblems(
	ctx context.Context,
	problemIDs []uint32,
) map[uint32]*ent.Problem {
	if len(problemIDs) == 0 {
		return make(map[uint32]*ent.Problem)
	}
	client := s.entClient()
	problems, err := client.Problem.Query().
		Where(entproblem.IDIn(problemIDs...)).
		All(ctx)
	if err != nil {
		s.log.Warnf("【subject-batchLoadProblems】查询失败: %v", err)
		return make(map[uint32]*ent.Problem)
	}
	result := make(map[uint32]*ent.Problem, len(problems))
	for _, p := range problems {
		result[p.ID] = p
	}
	return result
}

// batchLoadQuestionnaireItems 批量加载问卷条目。
func (s *SubjectService) batchLoadQuestionnaireItems(
	ctx context.Context,
	questionnaireID uint32,
) map[uint32]*ent.QuestionnaireItem {
	client := s.entClient()
	qItems, err := client.QuestionnaireItem.Query().
		Where(entqitem.QuestionnaireIDEQ(questionnaireID)).
		All(ctx)
	if err != nil {
		s.log.Warnf("【subject-batchLoadQuestionnaireItems】查询失败: %v", err)
		return make(map[uint32]*ent.QuestionnaireItem)
	}
	result := make(map[uint32]*ent.QuestionnaireItem, len(qItems))
	for _, qi := range qItems {
		result[qi.ID] = qi
	}
	return result
}

// buildReportAnswer 组装单条 ReportAnswer。
func (s *SubjectService) buildReportAnswer(
	pi struct {
		ItemID       uint32 `json:"itemId"`
		ProblemID    uint32 `json:"problemId"`
		QuestionType string `json:"questionType"`
		Value        string `json:"value"`
	},
	problemMap map[uint32]*ent.Problem,
	itemMap map[uint32]*ent.QuestionnaireItem,
) *mobileV1.ReportAnswer {
	ra := &mobileV1.ReportAnswer{
		ItemId:       pi.ItemID,
		ProblemId:    pi.ProblemID,
		QuestionType: pi.QuestionType,
		Value:        pi.Value,
	}

	// 选项值→选项文案映射(SINGLE/MULTIPLE;TEXT 取原文)
	var opts []*questionnaireV1.ProblemOption
	if p, ok := problemMap[pi.ProblemID]; ok && p != nil {
		opts = p.Options
	}
	ra.ValueDisplay = resolveAnswerDisplay(pi.QuestionType, pi.Value, opts)

	// 取题干标题（override_title 优先，缺省回退 problem.title）
	if qi, ok := itemMap[pi.ItemID]; ok && qi != nil {
		if qi.SortOrder != nil {
			ra.SortOrder = int32(*qi.SortOrder)
		}
		if qi.OverrideTitle != nil && *qi.OverrideTitle != "" {
			ra.Title = *qi.OverrideTitle
		} else if p, ok := problemMap[pi.ProblemID]; ok && p != nil {
			ra.Title = p.Title
		}
	} else if p, ok := problemMap[pi.ProblemID]; ok && p != nil {
		ra.Title = p.Title
	}

	// 题干为空时的降级展示
	if ra.Title == "" {
		ra.Title = "题目已更新"
	}

	return ra
}

// resolveAnswerDisplay 将作答值解析为可直接展示的文案。
// 选择题(SINGLE/MULTIPLE)把选项值映射为选项文案(映射不到回退原值),
// TEXT 等其他题型去掉 JSON 引号取原文;解析失败时回退原始串。
func resolveAnswerDisplay(
	questionType string,
	valueJSON string,
	options []*questionnaireV1.ProblemOption,
) string {
	trimmed := strings.TrimSpace(valueJSON)
	if trimmed == "" {
		return "—"
	}

	// 解析 JSON 值:字符串或字符串数组
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return trimmed
	}
	values := make([]string, 0, 4)
	switch v := parsed.(type) {
	case string:
		values = append(values, v)
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				values = append(values, s)
			}
		}
	default:
		return trimmed
	}
	if len(values) == 0 {
		return trimmed
	}

	// 选择题:选项值 → 选项文案
	if questionType == "SINGLE" || questionType == "MULTIPLE" {
		labelMap := make(map[string]string, len(options))
		for _, opt := range options {
			if opt == nil || opt.Value == nil || opt.Label == nil {
				continue
			}
			labelMap[*opt.Value] = *opt.Label
		}
		for i, v := range values {
			if label, ok := labelMap[v]; ok && label != "" {
				values[i] = label
			}
		}
	}

	return strings.Join(values, "，")
}

// loadActivityInfo 加载活动信息（筛查地点 + 活动基本信息）。
func (s *SubjectService) loadActivityInfo(
	ctx context.Context,
	subj *ent.Subject,
) (*mobileV1.ScreeningLocation, string, string, string, string, string) {
	emptyLoc := &mobileV1.ScreeningLocation{}
	if subj.ActivityID == nil {
		return emptyLoc, "", "", "", "", ""
	}

	client := s.entClient()
	activity, err := client.ActActivity.Query().
		Where(
			entactivity.IDEQ(*subj.ActivityID),
			entactivity.DeletedTokenEQ(0),
		).
		Only(ctx)
	if err != nil {
		// 活动已删除 → 降级返回空
		return emptyLoc, "", "", "", "", ""
	}

	loc := &mobileV1.ScreeningLocation{
		PlaceName: derefStr(activity.PlaceName),
		Address:   derefStr(activity.Address),
		Latitude:  derefFloat64(activity.Latitude),
		Longitude: derefFloat64(activity.Longitude),
	}

	var startDate, endDate string
	if activity.StartDate != nil {
		startDate = activity.StartDate.Format(time.RFC3339)
	}
	if activity.EndDate != nil {
		endDate = activity.EndDate.Format(time.RFC3339)
	}

	return loc,
		derefStr(activity.Name),
		derefStr(activity.PlaceName),
		derefStr(activity.Address),
		startDate,
		endDate
}

// derefStr 已在 wechat_auth_service.go 中定义。

// derefFloat64 安全解引用 float64 指针，nil 返回 0。
func derefFloat64(f *float64) float64 {
	if f == nil {
		return 0
	}
	return *f
}

// ==================== P1 用户端功能辅助方法(计划 869614)====================

// loadAudiogramCurves 加载受试者的听力图曲线(转换为 proto 消息)。
// 无数据时返回空数组(便于前端统一判断)。
func (s *SubjectService) loadAudiogramCurves(ctx context.Context, subjectID uint32) []*mobileV1.AudiogramCurve {
	// 调用 audiogram.go 中的加载函数
	curves := LoadAudiogramCurvesBySubject(ctx, s.entClient(), subjectID)
	if len(curves) == 0 {
		return []*mobileV1.AudiogramCurve{}
	}

	// 转换为 proto 消息(掩蔽/应答状态透传,供前端绘制掩蔽符号与无应答箭头)
	result := make([]*mobileV1.AudiogramCurve, 0, len(curves))
	for _, curve := range curves {
		points := make([]*mobileV1.AudiogramPoint, 0, len(curve.Points))
		for _, p := range curve.Points {
			pt := &mobileV1.AudiogramPoint{
				FreqHz:         p.FreqHz,
				ThresholdDb:    p.ThresholdDb,
				ResponseStatus: p.ResponseStatus,
			}
			if p.MaskingDb != nil {
				pt.MaskingDb = p.MaskingDb
			}
			if p.MaskingFreqHz != nil {
				pt.MaskingFreqHz = p.MaskingFreqHz
			}
			points = append(points, pt)
		}
		result = append(result, &mobileV1.AudiogramCurve{
			Side:       curve.Side,
			Conduction: curve.Conduction,
			Points:     points,
		})
	}

	return result
}

// loadOaeSummary 加载受试者的 OAE 摘要(转换为 proto 消息)。
// 无数据时返回 HasData=false 的消息体(便于前端统一判断)。
func (s *SubjectService) loadOaeSummary(ctx context.Context, subjectID uint32) *mobileV1.OaeSummary {
	data := LoadOaeSummaryBySubject(ctx, s.entClient(), subjectID)
	return &mobileV1.OaeSummary{
		DpGramPassCount:    data.DpGramPassCount,
		DpGramFailCount:    data.DpGramFailCount,
		TeOaeAcceptedCount: data.TeOaeAcceptedCount,
		TeOaeRejectedCount: data.TeOaeRejectedCount,
		HasData:            data.HasData,
	}
}

// computeHearingLossGradeProto 基于听力图曲线计算 WHO 1997 听力损失分级并转为 proto 消息。
// 无数据时返回 HasData=false 的消息体。
func computeHearingLossGradeProto(curves []*mobileV1.AudiogramCurve) *mobileV1.HearingLossGrade {
	// 将 proto 曲线转回领域类型(便于复用 ComputeHearingLossGrade)
	domainCurves := make([]AudiogramCurveData, 0, len(curves))
	for _, c := range curves {
		points := make([]AudiogramPointData, 0, len(c.Points))
		for _, p := range c.Points {
			points = append(points, AudiogramPointData{
				FreqHz:      p.FreqHz,
				ThresholdDb: p.ThresholdDb,
			})
		}
		domainCurves = append(domainCurves, AudiogramCurveData{
			Side:       c.Side,
			Conduction: c.Conduction,
			Points:     points,
		})
	}
	data := ComputeHearingLossGrade(domainCurves)
	return &mobileV1.HearingLossGrade{
		LeftPtaDb:        data.LeftPtaDb,
		RightPtaDb:       data.RightPtaDb,
		LeftWhoGrade:     data.LeftWhoGrade,
		RightWhoGrade:    data.RightWhoGrade,
		LeftGradeName:    data.LeftGradeName,
		RightGradeName:   data.RightGradeName,
		OverallWhoGrade:  data.OverallWhoGrade,
		OverallGradeName: data.OverallGradeName,
		HasData:          data.HasData,
	}
}
