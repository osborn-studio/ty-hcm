package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/middleware/auth"
	"go-wind-admin/pkg/oss"
)

// DoctorService 医生端服务(计划 367700 任务 0003):
// 工作台统计/受试者列表与详情/HS 编号识别/检测数据保存/全量结果聚合/完成检测。
// 复用 DAT 现有仓储，仅做权限包装与聚合查询。
type DoctorService struct {
	adminV1.DoctorServiceHTTPServer

	log *log.Helper

	doctorRepo         *data.DoctorRepo
	doctorActivityRepo *data.DoctorActivityRepo
	subjectRepo        *data.SubjectRepo
	resultRepo         *data.TestResultRepo
	answerRepo         *data.SubjectAnswerRepo
	queItemRepo        *data.QuestionnaireItemRepo
	problemRepo        *data.ProblemRepo
	deviceFileRepo     *data.DeviceFileRepo

	// DAT 同域服务：受试记录列表/详情/完成检测、检测结果批量保存均复用其实现，
	// 保证医生端与后台 DAT 页口径唯一（禁复制实现体，GLOBAL 代码复用红线）。
	datSubjectService    *DatSubjectService
	datTestResultService *DatTestResultService

	// 耳镜 PDF 报告存档（计划 203834 任务 0007）：上传落 MinIO + 建档
	otoscopyReportRepo *data.RptOtoscopyReportRepo
	minioClient        *oss.MinIOClient

	// 场次条目定义解析（计划 203834 任务 0013）：受试记录→活动场次→绑定组合→条目定义。
	// 录入页的 itemId/comboId 锚点唯一来源，组合明细装配复用 TST 服务不另起实现。
	activityRepo    *data.ActivityRepo
	tstComboService *TstTestComboService
	tstTypeRepo     *data.TstTestTypeRepo
}

// NewDoctorService 构造医生端服务（复用 DAT 现有仓储与同域服务，不新建 Repo）。
// 构造函数豁免 ≤4 参数红线（对齐 QUE/SurveyService 既有决策）。
func NewDoctorService(
	ctx *bootstrap.Context,
	doctorRepo *data.DoctorRepo,
	doctorActivityRepo *data.DoctorActivityRepo,
	subjectRepo *data.SubjectRepo,
	resultRepo *data.TestResultRepo,
	answerRepo *data.SubjectAnswerRepo,
	queItemRepo *data.QuestionnaireItemRepo,
	problemRepo *data.ProblemRepo,
	deviceFileRepo *data.DeviceFileRepo,
	datSubjectService *DatSubjectService,
	datTestResultService *DatTestResultService,
	otoscopyReportRepo *data.RptOtoscopyReportRepo,
	minioClient *oss.MinIOClient,
	activityRepo *data.ActivityRepo,
	tstComboService *TstTestComboService,
	tstTypeRepo *data.TstTestTypeRepo,
) *DoctorService {
	return &DoctorService{
		log:                  ctx.NewLoggerHelper("doctor/service"),
		doctorRepo:           doctorRepo,
		doctorActivityRepo:   doctorActivityRepo,
		subjectRepo:          subjectRepo,
		resultRepo:           resultRepo,
		answerRepo:           answerRepo,
		queItemRepo:          queItemRepo,
		problemRepo:          problemRepo,
		deviceFileRepo:       deviceFileRepo,
		datSubjectService:    datSubjectService,
		datTestResultService: datTestResultService,
		otoscopyReportRepo:   otoscopyReportRepo,
		minioClient:          minioClient,
		activityRepo:         activityRepo,
		tstComboService:      tstComboService,
		tstTypeRepo:          tstTypeRepo,
	}
}

// ListActivities 获取医生可参与的活动列表（计划 614626）
func (s *DoctorService) ListActivities(ctx context.Context, req *screeningV1.ListActivitiesRequest) (*screeningV1.ListActivitiesResponse, error) {
	// 入口日志
	s.log.WithContext(ctx).Infof("【医生端-ListActivities】请求=%+v", req)

	// 获取操作人信息
	operator, err := auth.FromContext(ctx)
	if err != nil {
		s.log.WithContext(ctx).Errorf("获取操作人信息失败: %v", err)
		return nil, adminV1.ErrorUnauthorized("未授权")
	}

	// 默认状态过滤
	statusFilter := req.StatusFilter
	if len(statusFilter) == 0 {
		statusFilter = []string{"PUBLISHED", "IN_PROGRESS"}
	}

	// 查询活动列表
	activities, err := s.doctorActivityRepo.ListActivities(ctx, operator.GetTenantId(), statusFilter)
	if err != nil {
		s.log.WithContext(ctx).Errorf("查询活动列表失败: %v", err)
		return nil, adminV1.ErrorInternalServerError("查询活动列表失败")
	}

	// 转换为 Proto 消息
	pbActivities := make([]*screeningV1.ActivityBrief, 0, len(activities))
	for _, act := range activities {
		pbActivities = append(pbActivities, &screeningV1.ActivityBrief{
			Id:          act.ID,
			Code:        act.Code,
			Name:        act.Name,
			StartDate:   act.StartDate,
			EndDate:     act.EndDate,
			Status:      act.Status,
			TestComboId: act.TestComboID,
			PlaceName:   act.PlaceName,
		})
	}

	return &screeningV1.ListActivitiesResponse{
		Activities: pbActivities,
	}, nil
}

// GetTestTypesByComboId 根据测试组合 ID 获取检测项目类型（计划 614626）
func (s *DoctorService) GetTestTypesByComboId(ctx context.Context, req *screeningV1.GetTestTypesByComboIdRequest) (*screeningV1.GetTestTypesByComboIdResponse, error) {
	// 入口日志
	s.log.WithContext(ctx).Infof("【医生端-GetTestTypesByComboId】请求=%+v", req)

	// 参数校验
	if req.ComboId == 0 {
		return nil, adminV1.ErrorBadRequest("组合ID不能为空")
	}

	// 查询检测项目类型
	testTypes, err := s.doctorActivityRepo.GetTestTypesByComboId(ctx, req.ComboId)
	if err != nil {
		s.log.WithContext(ctx).Errorf("查询检测项目类型失败: %v", err)
		return nil, adminV1.ErrorInternalServerError("查询检测项目类型失败")
	}

	// 转换为 Proto 消息
	pbTestTypes := make([]*screeningV1.TestTypeBrief, 0, len(testTypes))
	for _, tt := range testTypes {
		pbTestTypes = append(pbTestTypes, &screeningV1.TestTypeBrief{
			TypeCode: tt.TypeCode,
			TypeName: tt.TypeName,
		})
	}

	return &screeningV1.GetTestTypesByComboIdResponse{
		TestTypes: pbTestTypes,
	}, nil
}

// BindSubjectToActivity 受试者绑定活动（计划 614626）
func (s *DoctorService) BindSubjectToActivity(ctx context.Context, req *screeningV1.BindSubjectToActivityRequest) (*screeningV1.BindSubjectToActivityResponse, error) {
	// 入口日志
	s.log.WithContext(ctx).Infof("【医生端-BindSubjectToActivity】请求=%+v", req)

	// 参数校验
	if req.SubjectId == 0 || req.ActivityId == 0 {
		return nil, adminV1.ErrorBadRequest("受试者ID和活动ID不能为空")
	}

	// 绑定受试者到活动
	err := s.doctorActivityRepo.BindSubjectToActivity(ctx, req.SubjectId, req.ActivityId)
	if err != nil {
		s.log.WithContext(ctx).Errorf("绑定受试者到活动失败: %v", err)
		return nil, adminV1.ErrorInternalServerError("绑定失败")
	}

	return &screeningV1.BindSubjectToActivityResponse{
		Success: true,
		Message: "绑定成功",
	}, nil
}

// GetDashboardStats 获取工作台统计（今日待检/已检/异常）。
func (s *DoctorService) GetDashboardStats(ctx context.Context, req *screeningV1.GetDashboardStatsRequest) (*screeningV1.GetDashboardStatsResponse, error) {
	// 入口日志
	s.log.WithContext(ctx).Infof("【医生端-工作台统计】请求=%+v", req)

	// 获取当前操作人的租户 ID
	operator, err := auth.FromContext(ctx)
	if err != nil {
		s.log.WithContext(ctx).Errorf("获取操作人信息失败: %v", err)
		return nil, adminV1.ErrorUnauthorized("未认证")
	}

	// 调用 DoctorRepo 统计工作台数据
	stats, err := s.doctorRepo.CountDashboardStats(ctx, operator.GetTenantId())
	if err != nil {
		s.log.WithContext(ctx).Errorf("统计工作台数据失败: %v", err)
		return nil, adminV1.ErrorInternalServerError("统计数据查询失败")
	}

	// 获取当前日期
	currentDate := time.Now().Format("2006-01-02")

	return &screeningV1.GetDashboardStatsResponse{
		Stats: &screeningV1.DoctorDashboardStats{
			PendingCount:   uint32(stats.PendingCount),
			CompletedCount: uint32(stats.CompletedCount),
			AbnormalCount:  uint32(stats.AbnormalCount),
			CurrentDate:    currentDate,
		},
	}, nil
}

// 说明：HS 编号格式正则复用同包 subject_matcher.go 的 subjectNoPattern（`^HS-\d{8}$`），
// 与 C 端 generateSubjectNo 生成规则一致，不重复声明（GLOBAL 代码复用红线）。

// ListSubjects 受试者列表（按活动场次/状态筛选）。
// 复用 DAT 同域实现，口径唯一：场次参数二次校验 + 默认签到时间倒序 + 默认脱敏。
func (s *DoctorService) ListSubjects(ctx context.Context, req *paginationV1.PagingRequest) (*screeningV1.ListSubjectRecordResponse, error) {
	// 入口日志
	s.log.WithContext(ctx).Infof("【医生端-受试者列表】请求=%+v", req)
	// 入口校验
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	return s.datSubjectService.List(ctx, req)
}

// GetSubject 受试者详情（复用 DAT 同域实现；默认脱敏，姓名留姓氏、手机号掩中间四位）。
// 医生现场核验身份以 HS 编号为主锚点；如需明文另走 DAT 的审计化明文路由。
func (s *DoctorService) GetSubject(ctx context.Context, req *screeningV1.GetSubjectRecordRequest) (*screeningV1.SubjectRecord, error) {
	// 入口日志
	s.log.WithContext(ctx).Infof("【医生端-受试者详情】请求=%+v", req)
	// 入口校验
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	return s.datSubjectService.Get(ctx, req)
}

// ResolveBySubjectNo 按 HS 编号查找受试者（扫码枪/摄像头/手动输入三种识别方式的统一入口）。
func (s *DoctorService) ResolveBySubjectNo(ctx context.Context, req *screeningV1.ResolveBySubjectNoRequest) (*screeningV1.ResolveBySubjectNoResponse, error) {
	// 入口日志
	s.log.WithContext(ctx).Infof("【医生端-按编号查找】请求=%+v", req)
	// 入口校验
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 归一化（去空白 + 统一大写，现场手输容错）后校验格式
	no := strings.ToUpper(strings.TrimSpace(req.GetSubjectNo()))
	if !subjectNoPattern.MatchString(no) {
		return nil, adminV1.ErrorBadRequest("受试者编号格式不正确（应为 HS- 加 8 位数字）")
	}
	return s.resolveSubjectRecord(ctx, no)
}

// resolveSubjectRecord 按编号取受试记录：未命中返回空响应（subject=nil + HTTP 200）。
// 未命中不报 404 是 proto 契约（ResolveBySubjectNoResponse.subject 注明"未找到时返回 nil"），
// 便于前端区分「未找到该受试者」与「查找失败，请重试」两种提示。
func (s *DoctorService) resolveSubjectRecord(ctx context.Context, subjectNo string) (*screeningV1.ResolveBySubjectNoResponse, error) {
	// 租户隔离由 ent TenantPrivacy 在 Query 上自动注入，跨租户编号天然查不到
	entity, err := s.subjectRepo.GetBySubjectNo(ctx, subjectNo)
	if err != nil {
		s.log.WithContext(ctx).Errorf("按编号查找受试者失败 subjectNo=%s: %v", subjectNo, err)
		return nil, adminV1.ErrorInternalServerError("查找受试者失败")
	}
	// 未命中：空响应交前端提示，不泄漏编号是否存在于其他租户
	if entity == nil {
		return &screeningV1.ResolveBySubjectNoResponse{}, nil
	}
	// 命中：复用 DAT 详情口径（mapper 转换 + 默认脱敏），避免重复搬运字段
	record, err := s.datSubjectService.Get(ctx, &screeningV1.GetSubjectRecordRequest{
		QueryBy: &screeningV1.GetSubjectRecordRequest_Id{Id: entity.ID},
	})
	if err != nil {
		return nil, err
	}
	return &screeningV1.ResolveBySubjectNoResponse{Subject: record}, nil
}

// SaveTestResults 保存检测数据（批量）。
// 复用 DAT 同域实现，含：组合绑定行锁、乐观锁版本闸门、逐条目"有值或缺测"校验、
// PTA 重算与旅程状态推进——医生端与后台录入落库口径唯一。
func (s *DoctorService) SaveTestResults(ctx context.Context, req *screeningV1.BatchSaveTestResultRequest) (*screeningV1.BatchSaveTestResultResponse, error) {
	// 入口日志
	s.log.WithContext(ctx).Infof("【医生端-保存检测数据】subjectId=%d items=%d", req.GetSubjectId(), len(req.GetItems()))
	// 入口校验（详细校验由 DAT 侧 validateBatchSaveRequest 承担）
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	return s.datTestResultService.BatchSave(ctx, req)
}

// GetAllResults 获取全量检测结果（聚合问卷 + 检测数据）（计划 134054 任务 OT-3）。
func (s *DoctorService) GetAllResults(ctx context.Context, req *screeningV1.GetAllResultsRequest) (*screeningV1.GetAllResultsResponse, error) {
	// 入口日志
	s.log.WithContext(ctx).Infof("【医生端-全量结果】subjectId=%d", req.GetSubjectId())

	// 参数校验
	if req.GetSubjectId() == 0 {
		return nil, adminV1.ErrorBadRequest("subjectId 不能为空")
	}
	subjectID := req.GetSubjectId()

	// Step 1: 取受试者记录(复用 subjectRepo.GetRecord 走 mapper 转换)
	subjectRecord, err := s.subjectRepo.GetRecord(ctx, &screeningV1.GetSubjectRecordRequest{
		QueryBy: &screeningV1.GetSubjectRecordRequest_Id{Id: subjectID},
	})
	if err != nil {
		// Fallback: 门店端核销记录传的是 subjectRecordId（journey ID），尝试反查 subject_id
		if resolvedID, resolveErr := s.subjectRepo.GetSubjectIDByJourneyID(ctx, subjectID); resolveErr == nil && resolvedID > 0 {
			s.log.WithContext(ctx).Infof("【医生端-全量结果】subjectId=%d 未命中，按 journey ID 解析为 subjectId=%d", subjectID, resolvedID)
			subjectID = resolvedID
			subjectRecord, err = s.subjectRepo.GetRecord(ctx, &screeningV1.GetSubjectRecordRequest{
				QueryBy: &screeningV1.GetSubjectRecordRequest_Id{Id: subjectID},
			})
		}
	}
	if err != nil {
		s.log.WithContext(ctx).Errorf("查询 subject 失败: %v", err)
		return nil, err
	}
	if subjectRecord == nil {
		return nil, adminV1.ErrorNotFound("subject not found")
	}

	// Step 1.5: 运行时解析活动中文名(不落库,JOIN sys_act_activities.name;失败降级空串不阻断)
	// activityName 仅此接口按需填充,subject 表无冗余列(与 mobile/ver/fol 一致)
	// proto activity_name 为 optional(*string),用 trans.Ptr 包装值类型
	if aid := subjectRecord.GetActivityId(); aid > 0 {
		if act, actErr := s.activityRepo.Get(ctx, aid); actErr == nil && act != nil {
			subjectRecord.ActivityName = trans.Ptr(act.GetName())
		}
	}

	// Step 2: 取全部检测结果(批量,防 N+1)
	testResults, err := s.resultRepo.ListBySubject(ctx, subjectID)
	if err != nil {
		s.log.WithContext(ctx).Errorf("查询 testResults 失败: %v", err)
		return nil, adminV1.ErrorInternalServerError("查询检测数据失败")
	}

	// Step 3: 取问卷答卷(单条,按 subject+questionnaire 唯一)
	answer, err := s.answerRepo.GetBySubjectAndQuestionnaire(ctx, subjectID, subjectRecord.GetQuestionnaireId())
	if err != nil {
		s.log.WithContext(ctx).Warnf("查询答卷失败(降级为空): %v", err)
		answer = nil
	}

	// Step 4: 解码答卷为展示文案(题干+选项 label)
	var qaInfos []*screeningV1.QuestionnaireAnswerInfo
	if answer != nil {
		qaInfos = s.buildQuestionnaireAnswers(ctx, answer)
	}

	// Step 5: 转换检测结果为 proto
	pbResults := make([]*screeningV1.TestResult, 0, len(testResults))
	for _, row := range testResults {
		pbResults = append(pbResults, toProtoTestResult(row))
	}

	// Step 6: 两次批量查询加载最近有效纯音 Action；失败不阻断既有全量结果。
	audiogram, audiogramErr := s.loadLatestAudiogram(ctx, subjectID)
	if audiogramErr != nil {
		s.log.WithContext(ctx).Warnf("查询纯音听力图失败(降级为空): %v", audiogramErr)
	}

	return &screeningV1.GetAllResultsResponse{
		Subject:              subjectRecord,
		TestResults:          pbResults,
		QuestionnaireAnswers: qaInfos,
		Audiogram:            audiogram,
	}, nil
}

// buildQuestionnaireAnswers 将答卷解码为医生端展示结构(题干+可读答案+序号)。
// 容错原则:任一环节失败降级为原值,绝不 panic/500。
func (s *DoctorService) buildQuestionnaireAnswers(
	ctx context.Context,
	answer *ent.SubjectAnswer,
) []*screeningV1.QuestionnaireAnswerInfo {
	if answer == nil || answer.AnswersPayload == nil {
		return nil
	}
	rows := parseAnswerRows(answer.AnswersPayload)
	if len(rows) == 0 {
		return nil
	}

	// 构建题干索引(批量加载,禁 N+1)
	answersBy := map[uint32]*ent.SubjectAnswer{answer.SubjectID: answer}
	idx, err := buildAnswerTitleIndexWith(ctx, s.queItemRepo, s.problemRepo, answersBy)
	if err != nil {
		s.log.WithContext(ctx).Warnf("构建题干索引失败(降级为原值): %v", err)
		idx = nil
	}

	out := make([]*screeningV1.QuestionnaireAnswerInfo, 0, len(rows))
	for i, row := range rows {
		qa := &screeningV1.QuestionnaireAnswerInfo{
			QuestionOrder: uint32(i + 1),
		}
		if idx != nil {
			qa.QuestionTitle = idx.titleFor(row)
			// 答案值:优先按题型解析为选项 label;空值回退到原始展示值
			if label := resolveCellLabel(row, idx); label != "" {
				qa.AnswerValue = label
			} else {
				qa.AnswerValue = row.Value
			}
		} else {
			// 兜底:无索引时用问题 ID 作题干,原值作答案
			qa.QuestionTitle = fmt.Sprintf("题目%d", row.ProblemID)
			qa.AnswerValue = row.Value
		}
		out = append(out, qa)
	}
	return out
}

// CompleteTest 完成检测（推进状态机 →TESTED 并落筛查时间）。
// 复用 DAT 同域实现，含：已完成幂等短路、绑定行锁、逐条目"有值或缺测"校验、未决项收集。
func (s *DoctorService) CompleteTest(ctx context.Context, req *screeningV1.CompleteTestRequest) (*screeningV1.CompleteTestResponse, error) {
	// 入口日志
	s.log.WithContext(ctx).Infof("【医生端-完成检测】subjectId=%d", req.GetId())
	// 入口校验
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	return s.datSubjectService.CompleteTest(ctx, req)
}
