package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/timestamppb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/rptreport"
	entsubject "go-wind-admin/app/admin/service/internal/data/ent/subject"
	appViewer "go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/middleware/auth"
	"go-wind-admin/pkg/oss"
	"go-wind-admin/pkg/task"
)

// 报告产物常量(设计 §4.1 RPT-R40/R42)
const (
	rptReportBucket  = "reports" // MinIO 逻辑桶
	rptReportMaxSize = 10 << 20  // 单份 PDF 上限 10MB(RPT-R42)
)

// 报告状态过滤合法值(RPT-R21;NONE=未生成)。
var rptReportStatusFilters = map[string]bool{
	"NONE": true, "GENERATING": true, "SUCCEEDED": true, "FAILED": true,
}

// RptReportService 检测报告管理服务(计划 805779 任务 0006):
// List 报告列表 / ListVersions 版本历史 / Generate 生成分派 / GetSummary 汇总 / Download 文件流。
type RptReportService struct {
	adminV1.RptReportServiceHTTPServer

	log *log.Helper

	repo          *data.RptReportRepo         // 报告记录仓储
	subjectRepo   *data.SubjectRepo           // 受试记录仓储(状态门槛校验/旅程推进)
	assembler     *RptSummaryAssembler        // 汇总装配器(两出口共用)
	renderer      ReportRenderer              // PDF 渲染器(worker 消费)
	mc            *oss.MinIOClient            // 对象存储客户端
	operationRepo *data.OperationAuditLogRepo // 操作审计仓储(RPT-R08,计划 565335)
	folService    *FollowUpService            // FOL 分流契约(SM-09 旁路触发,v1.2 计划 055937)
	otoscopyRepo  *data.RptOtoscopyReportRepo // 耳镜 PDF 存档仓储(生成时取最新一份拼接,计划 203834 任务 0008)

	// 产物写入函数(默认 MinIO 实现;同包单测可替身隔离对象存储)
	objectPut func(ctx context.Context, ref ossObjectRef, data []byte) error

	taskScheduler TaskScheduler // Asynq 任务调度器(Asynq server 初始化时注入)
}

// NewRptReportService 构造检测报告服务(构造函数豁免 ≤4 参数红线,对齐既有 service 决策)。
func NewRptReportService(
	ctx *bootstrap.Context,
	repo *data.RptReportRepo,
	subjectRepo *data.SubjectRepo,
	assembler *RptSummaryAssembler,
	mc *oss.MinIOClient,
	operationRepo *data.OperationAuditLogRepo,
	folService *FollowUpService,
	otoscopyRepo *data.RptOtoscopyReportRepo,
) *RptReportService {
	svc := &RptReportService{
		log:           ctx.NewLoggerHelper("service/rpt-report"),
		repo:          repo,
		subjectRepo:   subjectRepo,
		assembler:     assembler,
		renderer:      NewReportRenderer(),
		mc:            mc,
		operationRepo: operationRepo,
		folService:    folService,
		otoscopyRepo:  otoscopyRepo,
	}
	// 产物写入默认走 MinIO(单测以字段替身覆盖)
	svc.objectPut = svc.defaultObjectPut
	return svc
}

// RegisterTaskScheduler 由 Asynq server 初始化时注入任务调度器。
func (s *RptReportService) RegisterTaskScheduler(scheduler TaskScheduler) {
	s.taskScheduler = scheduler
}

// enqueueGenerate 投递报告生成任务(告警不阻断,RPT-R02;旁路兜底:列表手动生成)。
func (s *RptReportService) enqueueGenerate(subjectID, reportID uint32) {
	if s.taskScheduler == nil {
		s.log.Warnf("task scheduler 未注册,受试记录 %d 报告 %d 暂不生成", subjectID, reportID)
		return
	}
	if err := s.taskScheduler.NewTask(task.RptGenerateTaskType,
		&task.RptGenerateTaskData{SubjectId: subjectID, ReportId: reportID}); err != nil {
		s.log.Errorf("enqueue rpt generate task failed: %s", err.Error())
	}
}

// EnqueueAutoGenerate 完成检测自动触发入口(DAT 挂接调用,ReportId=0 表自动首版)。
func (s *RptReportService) EnqueueAutoGenerate(subjectID uint32) {
	s.enqueueGenerate(subjectID, 0)
}

// ==================== List 报告列表 ====================

// parseRptListFilter 解析列表检索条件(query JSON 键:activity_code/keyword/screened_from/screened_to/report_status)。
func parseRptListFilter(req *paginationV1.PagingRequest) (*data.RptReportListFilter, error) {
	f := &data.RptReportListFilter{Page: int32(req.GetPage()), PageSize: int32(req.GetPageSize())}
	// query JSON 解析(空=仅默认窗)
	q := strings.TrimSpace(req.GetQuery())
	if q != "" {
		var m map[string]any
		if err := json.Unmarshal([]byte(q), &m); err != nil {
			return nil, adminV1.ErrorBadRequest("查询参数格式错误")
		}
		f.ActivityCode = strAt(m, "activity_code")
		f.Keyword = strAt(m, "keyword")
		f.ReportStatus = strings.ToUpper(strAt(m, "report_status"))
		var err error
		if f.ScreenedFrom, err = timeAt(m, "screened_from"); err != nil {
			return nil, err
		}
		if f.ScreenedTo, err = timeAt(m, "screened_to"); err != nil {
			return nil, err
		}
	}
	return f, validateRptListFilter(f)
}

// validateRptListFilter 过滤条件校验:场次必填/状态枚举/6 个月窗(BR-07/AC-16)。
func validateRptListFilter(f *data.RptReportListFilter) error {
	if strings.TrimSpace(f.ActivityCode) == "" {
		return adminV1.ErrorBadRequest("场次参数缺失")
	}
	// 报告状态枚举守卫
	if f.ReportStatus != "" && !rptReportStatusFilters[f.ReportStatus] {
		return adminV1.ErrorBadRequest("报告状态参数非法")
	}
	// 默认窗:最近 6 个月;显式起点早于窗底 → 参数校验失败(D-02 硬约束)
	floor := sixMonthsFloor(time.Now())
	if f.ScreenedFrom == nil {
		f.ScreenedFrom = &floor
	} else if f.ScreenedFrom.Before(floor) {
		return adminV1.ErrorBadRequest("查询时间范围超出最近 6 个月")
	}
	// 时间窗自洽
	if f.ScreenedTo != nil && f.ScreenedTo.Before(*f.ScreenedFrom) {
		return adminV1.ErrorBadRequest("时间范围起止颠倒")
	}
	return nil
}

// strAt 取 query JSON 字符串键(缺省空串)。
func strAt(m map[string]any, key string) string {
	if v, ok := m[key]; ok {
		if s, ok2 := v.(string); ok2 {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// timeAt 取 query JSON RFC3339 时间键(缺省 nil;非法格式报参数错误)。
func timeAt(m map[string]any, key string) (*time.Time, error) {
	s := strAt(m, key)
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil, adminV1.ErrorBadRequest("时间参数格式错误(RFC3339)")
	}
	return &t, nil
}

// List 报告列表(受试记录主行左连最新报告,RPT-R20/R21)。
func (s *RptReportService) List(ctx context.Context, req *paginationV1.PagingRequest) (*screeningV1.ListRptReportRowResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	s.log.Infof("【检测报告管理-报告列表】请求=%s", req.String())
	filter, err := parseRptListFilter(req)
	if err != nil {
		return nil, err
	}
	// 主查询 + 页内批量取最新版本(禁 N+1)
	rows, total, err := s.repo.ListSubjectsForReports(ctx, filter)
	if err != nil {
		return nil, err
	}
	ids := make([]uint32, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	latest, latestOK, err := s.repo.LatestBySubjectIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	return buildRptListResponse(rows, total, latest, latestOK), nil
}

// buildRptListResponse 纯组装:受试字段 + 最新报告摘要 + 默认下载目标。
func buildRptListResponse(rows []*ent.Subject, total int, latest, latestOK map[uint32]*ent.RptReport) *screeningV1.ListRptReportRowResponse {
	resp := &screeningV1.ListRptReportRowResponse{Total: uint64(total)}
	for _, subj := range rows {
		row := &screeningV1.RptReportListRow{
			SubjectRecordId: trans.Ptr(subj.ID),
			SubjectNo:       trans.Ptr(subj.SubjectNo),
			Name:            trans.Ptr(subj.Name),
			JourneyStatus:   trans.Ptr(string(subj.JourneyStatus)),
			ScreenedAt:      tsOrNilRpt(subj.ScreenedAt),
			LatestReport:    data.RptReportToDTO(latest[subj.ID]),
		}
		// 最新已生成版本(预览/下载默认目标,RPT-R23)
		if ok := latestOK[subj.ID]; ok != nil {
			row.LatestSucceededReportId = trans.Ptr(ok.ID)
			row.LatestSucceededVersion = trans.Ptr(ok.Version)
		}
		resp.Items = append(resp.Items, row)
	}
	return resp
}

// ==================== ListVersions 版本历史 ====================

// ListVersions 某受试记录全部报告版本(RPT-R22)。
func (s *RptReportService) ListVersions(ctx context.Context, req *screeningV1.ListRptReportVersionRequest) (*screeningV1.ListRptReportVersionResponse, error) {
	if req == nil || req.GetSubjectRecordId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	s.log.Infof("【检测报告管理-版本历史】请求=%s", req.String())
	rows, err := s.repo.ListVersions(ctx, req.GetSubjectRecordId())
	if err != nil {
		return nil, err
	}
	resp := &screeningV1.ListRptReportVersionResponse{Total: uint64(len(rows))}
	for _, row := range rows {
		resp.Items = append(resp.Items, data.RptReportToDTO(row))
	}
	return resp, nil
}

// ==================== Generate 生成分派 ====================

// Generate 生成/重新生成/失败重试(按当前状态分派,RPT-R03/R05)。
func (s *RptReportService) Generate(ctx context.Context, req *screeningV1.GenerateRptReportRequest) (*screeningV1.GenerateRptReportResponse, error) {
	if req == nil || req.GetSubjectRecordId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	s.log.Infof("【检测报告管理-生成报告】请求=%s", req.String())
	subjectID := req.GetSubjectRecordId()
	// 前置校验:journey ≥ TESTED(RPT-R03)
	if err := s.ensureTested(ctx, subjectID); err != nil {
		return nil, err
	}
	// 操作人(测试/系统上下文缺省时回落 system,复用统一解析)
	username, userID := s.resolveOperator(ctx)
	row, action, err := s.dispatchGenerate(ctx, subjectID, userID)
	if err != nil {
		return nil, err
	}
	// 投递任务(携报告行 ID)
	s.enqueueGenerate(subjectID, row.ID)
	// 受理审计(RPT-R08:生成/重试/重新生成含操作人与版本)
	s.auditReportAction(ctx, &rptAuditEntry{
		Action:   action,
		Username: username,
		UserID:   userID,
		Report:   row,
		Status:   string(rptreport.StatusGenerating),
		Success:  true,
	})
	return &screeningV1.GenerateRptReportResponse{
		ReportId: row.ID,
		Version:  row.Version,
		Status:   string(rptreport.StatusGenerating),
	}, nil
}

// ensureTested 受试记录存在且已完成检测(journey ≥ TESTED)。
func (s *RptReportService) ensureTested(ctx context.Context, subjectID uint32) error {
	subj, err := s.subjectRepo.GetEntityAdmin(ctx, subjectID)
	if err != nil {
		return err
	}
	if subj == nil {
		return adminV1.ErrorNotFound("受试记录不存在")
	}
	// rank 比较复用状态机集合(禁散落 rank 逻辑)
	if data.JourneyRank(subj.JourneyStatus) < data.JourneyRank(entsubject.JourneyStatusTested) {
		return adminV1.ErrorBadRequest("该受试者尚未完成检测")
	}
	return nil
}

// dispatchGenerate 按最新版本状态分派:最新失败→重试复用版本;其余→新版本建行(生成中由临界区拦截)。
// 返回报告行与审计动作语义(GENERATE/RETRY/REGENERATE,计划 565335)。
func (s *RptReportService) dispatchGenerate(ctx context.Context, subjectID uint32, userID *uint32) (*ent.RptReport, string, error) {
	latest, _, err := s.repo.LatestBySubjectIDs(ctx, []uint32{subjectID})
	if err != nil {
		return nil, "", err
	}
	// 最新版本失败 → 重试(RPT-R05 复用版本号)
	if last := latest[subjectID]; last != nil && last.Status == rptreport.StatusFailed {
		row, rerr := s.repo.RetryFailed(ctx, last.ID)
		return row, rptAuditActionRetry, rerr
	}
	// 未生成→首版生成;已生成→重新生成(版本+1;手动触发人落列)
	trig := data.RptGenerateTrigger{Type: rptreport.TriggerTypeManual, UserID: userID}
	row, _, err := s.repo.CreateForGenerate(ctx, subjectID, trig)
	if err != nil {
		return nil, "", err
	}
	// 首版=生成,后续版本=重新生成
	action := rptAuditActionGenerate
	if row.Version > 1 {
		action = rptAuditActionRegen
	}
	return row, action, nil
}

// ==================== GetSummary 汇总详情 ====================

// GetSummary 报告内容汇总(三部分+结论实时聚合,RPT-03/RPT-R32)。
func (s *RptReportService) GetSummary(ctx context.Context, req *screeningV1.GetRptReportSummaryRequest) (*screeningV1.RptReportSummary, error) {
	if req == nil || req.GetSubjectRecordId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	s.log.Infof("【检测报告管理-报告汇总】请求=%s", req.String())
	bundle, err := s.assembler.BuildSummary(ctx, req.GetSubjectRecordId())
	if err != nil {
		return nil, err
	}
	// v1.2:抬头旅程状态聚合覆盖(分流后显示 FOL 漏斗态,RPT-R55;失败降级 DAT 表状态)
	s.applyAggregatedJourney(ctx, bundle)
	// 最新已生成版本展示串(空=未生成)
	latestVersion := ""
	_, latestOK, err := s.repo.LatestBySubjectIDs(ctx, []uint32{req.GetSubjectRecordId()})
	if err != nil {
		return nil, err
	}
	if ok := latestOK[req.GetSubjectRecordId()]; ok != nil {
		latestVersion = fmt.Sprintf("v%d", ok.Version)
	}
	return rptSummaryToProto(bundle, latestVersion), nil
}

// ==================== DispatchBackfill 存量分流补偿(RD-15,计划 055937) ====================

// rptBackfillPageSize 补偿扫描页大小(游标分页,一次一页禁逐条)。
const rptBackfillPageSize = 500

// DispatchBackfill 存量分流补偿(设计 §3.8.4:分页扫描 REPORTED 存量逐条 SM-09 分流,幂等可对账)。
// 审计记录真实调用人;扫描与分流切 SystemViewer 上下文(跨租户,对齐 RPT-R44)。
func (s *RptReportService) DispatchBackfill(ctx context.Context, req *screeningV1.DispatchBackfillRequest) (*screeningV1.DispatchBackfillResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	s.log.Infof("【检测报告管理-存量分流补偿】请求=%s", req.String())
	// 调用人身份(审计留痕);扫描/分流以系统身份执行
	username, userID := s.resolveOperator(ctx)
	sysCtx := appViewer.NewSystemViewerContext(ctx)
	resp := &screeningV1.DispatchBackfillResponse{}
	cursor := uint32(0)
	// 游标分页扫描直至取尽
	for {
		subjects, err := s.subjectRepo.ListReportedPage(sysCtx, cursor, rptBackfillPageSize)
		if err != nil {
			return nil, err
		}
		if len(subjects) == 0 {
			break
		}
		s.backfillPage(sysCtx, subjects, &backfillPageParams{Resp: resp, Username: username, UserID: userID})
		cursor = subjects[len(subjects)-1].ID
	}
	s.log.Infof("存量分流补偿完成 scanned=%d pending=%d ended=%d noop=%d failed=%d",
		resp.Scanned, resp.PendingFollowup, resp.Ended, resp.Noop, resp.Failed)
	return resp, nil
}

// backfillPageParams 单页补偿参数对象(方法参数 ≤4 约束)。
type backfillPageParams struct {
	Resp     *screeningV1.DispatchBackfillResponse // 计数聚合出参
	Username string                                // 审计调用人展示名
	UserID   *uint32                               // 审计调用人 ID
}

// backfillPage 单页补偿:批量取最新成功版本(审计锚点)后逐条分流计数(单条失败不中断整体)。
func (s *RptReportService) backfillPage(ctx context.Context, subjects ent.Subjects, p *backfillPageParams) {
	// 页内一次批量取最新成功版本(禁 N+1)
	ids := make([]uint32, 0, len(subjects))
	for _, subj := range subjects {
		ids = append(ids, subj.ID)
	}
	_, latestOK, err := s.repo.LatestBySubjectIDs(ctx, ids)
	if err != nil {
		// 整页取数失败:全部计失败(下次执行幂等重试)
		s.log.Errorf("补偿页取最新版本失败: %s", err.Error())
		p.Resp.Scanned += uint32(len(subjects))
		p.Resp.Failed += uint32(len(subjects))
		return
	}
	// 逐条分流(复用 worker 同一路径含审计)
	for _, subj := range subjects {
		p.Resp.Scanned++
		row := latestOK[subj.ID]
		// REPORTED 必有成功版本(RPT-R07);缺失属脏数据,计失败留日志
		if row == nil {
			s.log.Errorf("补偿跳过:REPORTED 记录无成功版本 subject=%d", subj.ID)
			p.Resp.Failed++
			continue
		}
		s.countBackfillOutcome(p.Resp, s.dispatchWithAudit(ctx, &rptDispatchParams{
			Subj: subj, Row: row, Username: p.Username, UserID: p.UserID,
		}))
	}
}

// countBackfillOutcome 按分流结果累加计数(五计数对账,AC-26)。
func (s *RptReportService) countBackfillOutcome(resp *screeningV1.DispatchBackfillResponse, status string) {
	switch status {
	case string(DispatchedPendingFollowup):
		resp.PendingFollowup++
	case string(DispatchedEnded):
		resp.Ended++
	case string(DispatchNoop):
		resp.Noop++
	default:
		// FAILED 或依赖缺失空串
		resp.Failed++
	}
}

// resolveOperator 取调用人身份(缺省回落 system,对齐受理审计范式)。
func (s *RptReportService) resolveOperator(ctx context.Context) (string, *uint32) {
	username, userID := "system", (*uint32)(nil)
	if operator, err := auth.FromContext(ctx); err == nil {
		// 用户名缺省(异常令牌形态)回落 system
		if name := trans.StringValue(operator.Username); name != "" {
			username = name
		}
		userID = trans.Ptr(operator.UserId)
	}
	return username, userID
}

// applyAggregatedJourney 抬头旅程状态聚合覆盖(RPT-R55:FOL 已分流则以漏斗态展示;失败降级 DAT 表状态,不阻断汇总)。
func (s *RptReportService) applyAggregatedJourney(ctx context.Context, bundle *RptSummaryBundle) {
	// 依赖未注入(测试裸构造等异常形态)直接跳过
	if s.folService == nil || bundle == nil || bundle.Subject == nil {
		return
	}
	// 单条走批量方法(单元素集合,禁新增单条查询,RPT-R55)
	mapped, err := s.folService.MapAggregatedJourneyBySubjectIds(ctx, []uint32{bundle.Subject.ID})
	if err != nil {
		// 聚合失败降级:沿用 DAT 表状态(设计 §1 原则 7)
		s.log.Errorf("旅程聚合读取失败 subject=%d: %s", bundle.Subject.ID, err.Error())
		return
	}
	// 命中覆盖(仅内存展示态,不落库);未命中沿用 DAT 表状态
	if st, ok := mapped[bundle.Subject.ID]; ok {
		bundle.Subject.JourneyStatus = st
	}
}

// ==================== Download 文件流(手动路由消费) ====================

// Download PDF 下载/预览(RPT-R24/R25;手动文件流路由消费,租户隔离由 viewer 注入)。
func (s *RptReportService) Download(ctx context.Context, req *screeningV1.DownloadRptReportRequest) (*screeningV1.DownloadRptReportResponse, error) {
	if req == nil || req.GetReportId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	s.log.Infof("【检测报告管理-文件获取】请求=%s", req.String())
	row, err := s.repo.GetByID(ctx, req.GetReportId())
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, adminV1.ErrorNotFound("报告记录不存在")
	}
	// 仅已生成版本可获取
	if row.Status != rptreport.StatusSucceeded {
		return nil, adminV1.ErrorBadRequest("报告尚未生成成功")
	}
	// 三方调用日志(GLOBAL 日志规范)
	s.log.Infof("【检测报告管理】调用远程接口-MinIO取回, 请求=bucket:%s key:%s", row.StorageBucket, row.StorageKey)
	fileData, err := fetchOSSObject(ctx, s.mc, ossObjectRef{Bucket: row.StorageBucket, Key: row.StorageKey})
	if err != nil {
		s.log.Errorf("fetch report object failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("报告文件缺失，请重新生成")
	}
	s.log.Infof("【检测报告管理】调用远程接口-MinIO取回, 响应=size:%d", len(fileData))
	return &screeningV1.DownloadRptReportResponse{
		FileName: row.FileName,
		Mime:     "application/pdf",
		File:     fileData,
	}, nil
}

// tsOrNilRpt 可空时间转 Timestamp(nil 安全)。
func tsOrNilRpt(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}
