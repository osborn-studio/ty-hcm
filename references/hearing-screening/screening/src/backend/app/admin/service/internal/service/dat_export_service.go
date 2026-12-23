package service

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/minio/minio-go/v7"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"github.com/xuri/excelize/v2"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	auditV1 "go-wind-admin/api/gen/go/audit/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
	"go-wind-admin/pkg/middleware/auth"
	"go-wind-admin/pkg/oss"
	"go-wind-admin/pkg/task"
)

// 导出常量(PRD §5.4)
const (
	exportRowLimit    = 50000               // 单次导出行数上限
	exportActiveLimit = 2                   // 同用户进行中任务上限
	exportPageSize    = 500                 // worker 分批页大小(禁全量加载)
	exportBucket      = "dat-exports"       // 产物逻辑桶
	exportRetention   = 30 * 24 * time.Hour // 产物保留期(过期清理)
)

// DatExportService DAT 数据导出服务(计划 220945 任务 0010):
// Create 预检入队 / List 本人任务 / Get 详情+预签名下载 / AsyncExport worker / AsyncCleanup 30 天清理。
type DatExportService struct {
	adminV1.DatExportServiceHTTPServer

	log *log.Helper

	subjectRepo    *data.SubjectRepo
	resultRepo     *data.TestResultRepo
	answerRepo     *data.SubjectAnswerRepo
	exportRepo     *data.ExportTaskRepo
	operationRepo  *data.OperationAuditLogRepo
	columnAssembler *DatColumnAssembler
	mc             *oss.MinIOClient

	// 任务调度器(asynq_server 注入)
	taskScheduler TaskScheduler
}

// NewDatExportService 构造 DAT 导出服务(列结构装配收敛至 DatColumnAssembler,与列表 ListColumns 同源)。
func NewDatExportService(
	ctx *bootstrap.Context,
	subjectRepo *data.SubjectRepo,
	resultRepo *data.TestResultRepo,
	answerRepo *data.SubjectAnswerRepo,
	exportRepo *data.ExportTaskRepo,
	operationRepo *data.OperationAuditLogRepo,
	columnAssembler *DatColumnAssembler,
	mc *oss.MinIOClient,
) *DatExportService {
	return &DatExportService{
		log:             ctx.NewLoggerHelper("dat/export/service"),
		subjectRepo:     subjectRepo,
		resultRepo:      resultRepo,
		answerRepo:      answerRepo,
		exportRepo:      exportRepo,
		operationRepo:   operationRepo,
		columnAssembler: columnAssembler,
		mc:              mc,
	}
}

// RegisterTaskScheduler 注入 Asynq 调度器(asynq_server 启动时调用)。
func (s *DatExportService) RegisterTaskScheduler(scheduler TaskScheduler) {
	s.taskScheduler = scheduler
}

// Create 创建导出任务:场次窗口校验 → 行数/并发预检 → 建任务行 → 入队 → 审计。
func (s *DatExportService) Create(ctx context.Context, req *screeningV1.CreateExportTaskRequest) (*screeningV1.CreateExportTaskResponse, error) {
	s.log.Infof("【DAT-创建导出】请求=%s", req.String())
	if req == nil || req.GetActivityCode() == "" {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	// 场次 6 个月窗口(与列表同口径)
	if err = assertSessionWindow(ctx, s.subjectRepo, req.GetActivityCode()); err != nil {
		return nil, err
	}
	rowCount, err := s.precheck(ctx, req, operator.UserId)
	if err != nil {
		return nil, err
	}
	// 建任务行(PENDING)+ 入队
	id, err := s.exportRepo.CreateTask(ctx, req.GetActivityCode(), req.FilterJson, operator.TenantId, &operator.UserId)
	if err != nil {
		return nil, err
	}
	s.enqueueExport(id)
	// 操作审计(条件+预检行数,best-effort)
	s.auditCreate(ctx, operator.TenantId, operator.UserId, id, req, rowCount)
	return &screeningV1.CreateExportTaskResponse{Id: &id}, nil
}

// precheck 导出预检:行数 ≤50000 + 同用户进行中 ≤2(过滤键与列表同源剥离)。
func (s *DatExportService) precheck(ctx context.Context, req *screeningV1.CreateExportTaskRequest, userID uint32) (int, error) {
	merged := mergeActivityFilter(req.FilterJson, req.GetActivityCode())
	filter, cleaned := extractSubjectFilters(merged)
	count, err := s.subjectRepo.CountPaged(ctx, &paginationV1.PagingRequest{
		FilteringType: &paginationV1.PagingRequest_Query{Query: cleaned},
	}, filter)
	if err != nil {
		return 0, err
	}
	// 行数上限
	if count > exportRowLimit {
		return 0, adminV1.ErrorBadRequest("导出行数(%d)超出上限(%d),请缩小范围", count, exportRowLimit)
	}
	// 并发上限
	active, err := s.exportRepo.CountActive(ctx, userID)
	if err != nil {
		return 0, err
	}
	if active >= exportActiveLimit {
		return 0, adminV1.ErrorConflict("存在进行中的导出任务，请稍后")
	}
	return count, nil
}

// enqueueExport 投递导出任务(调度器未注册仅告警,任务停留 PENDING 可重启补偿)。
func (s *DatExportService) enqueueExport(taskID uint32) {
	if s.taskScheduler == nil {
		s.log.Warnf("task scheduler 未注册,导出任务 %d 暂不执行", taskID)
		return
	}
	if err := s.taskScheduler.NewTask(task.DatExportTaskType, &task.DatExportTaskData{TaskId: taskID}); err != nil {
		s.log.Errorf("enqueue export task failed: %s", err.Error())
	}
}

// auditCreate 导出创建操作审计(BR-03;失败仅告警)。
func (s *DatExportService) auditCreate(ctx context.Context, tenantID *uint32, userID, taskID uint32, req *screeningV1.CreateExportTaskRequest, rowCount int) {
	resourceType := "dat_export"
	resourceID := uintToStr(taskID)
	after := fmt.Sprintf(`{"activityCode":%q,"filter":%q,"precheckRows":%d}`,
		req.GetActivityCode(), req.GetFilterJson(), rowCount)
	success := true
	auditReq := &auditV1.CreateOperationAuditLogRequest{Data: &auditV1.OperationAuditLog{
		TenantId:     tenantID,
		UserId:       &userID,
		ResourceType: &resourceType,
		ResourceId:   &resourceID,
		AfterData:    &after,
		Success:      &success,
	}}
	if err := s.operationRepo.Create(ctx, auditReq); err != nil {
		s.log.Warnf("export create audit failed: %v", err)
	}
}

// List 分页查询导出任务(仅本人)。
func (s *DatExportService) List(ctx context.Context, req *paginationV1.PagingRequest) (*screeningV1.ListExportTaskResponse, error) {
	s.log.Infof("【DAT-导出任务列表】请求=%s", req.String())
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.exportRepo.List(ctx, req, operator.UserId)
}

// Get 任务详情(仅归属人;SUCCEEDED 且产物在时附预签名下载地址,过期已清理则无)。
func (s *DatExportService) Get(ctx context.Context, req *screeningV1.GetExportTaskRequest) (*screeningV1.ExportTask, error) {
	s.log.Infof("【DAT-导出任务详情】请求=%s", req.String())
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := s.exportRepo.GetEntity(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	if entity == nil {
		return nil, adminV1.ErrorNotFound("导出任务不存在")
	}
	// 归属校验:仅本人可查看/下载
	if entity.CreatedBy == nil || *entity.CreatedBy != operator.UserId {
		return nil, adminV1.ErrorForbidden("仅任务归属人可查看")
	}
	dto, err := s.exportRepo.Get(ctx, &screeningV1.GetExportTaskRequest{QueryBy: &screeningV1.GetExportTaskRequest_Id{Id: req.GetId()}, ViewMask: req.ViewMask})
	if err != nil {
		return nil, err
	}
	// 产物可下载:附预签名地址
	if string(entity.Status) == "SUCCEEDED" && entity.StorageKey != "" {
		if link, perr := s.presignDownload(ctx, entity); perr == nil {
			dto.DownloadUrl = &link
		}
	}
	return dto, nil
}

// presignDownload 生成产物预签名下载地址(15 分钟有效,附下载文件名)。
func (s *DatExportService) presignDownload(ctx context.Context, entity *ent.ExportTask) (string, error) {
	bucketName, objectName := s.mc.ResolveBucketObject(entity.StorageBucket, entity.StorageKey)
	params := url.Values{}
	params.Set("response-content-disposition", fmt.Sprintf(`attachment; filename="%s"`, entity.FileName))
	u, err := s.mc.GetClient().PresignedGetObject(ctx, bucketName, objectName, 15*time.Minute, params)
	if err != nil {
		s.log.Errorf("presign export download failed: %s", err.Error())
		return "", err
	}
	return u.String(), nil
}

// AsyncExport dat:export worker:认领 → 分批查询组装 xlsx → MinIO → 终态。
// 业务失败落 FAILED 不重试;基础设施失败返回 err 交退避重试(状态回 PENDING 由重试续跑? Asynq 重试
// 时 MarkRunning 条件不满足——故本 worker 失败一律落 FAILED 终态,由用户重新发起,语义最简)。
func (s *DatExportService) AsyncExport(taskType string, td *task.DatExportTaskData) error {
	// 载荷非法:不重试
	if td == nil || td.TaskId == 0 {
		s.log.Errorf("[%s] 导出任务载荷非法", taskType)
		return nil
	}
	ctx := viewer.NewSystemViewerContext(context.Background())
	// 条件认领(PENDING→RUNNING;已认领/终态幂等跳过)
	ok, err := s.exportRepo.MarkRunning(ctx, td.TaskId)
	if err != nil {
		return err
	}
	if !ok {
		s.log.Warnf("[%s] 导出任务 %d 非 PENDING,跳过", taskType, td.TaskId)
		return nil
	}
	entity, err := s.exportRepo.GetEntity(ctx, td.TaskId)
	if err != nil || entity == nil {
		return err
	}
	if runErr := s.runExport(ctx, entity); runErr != nil {
		// 统一落 FAILED(可读原因),用户可重新发起
		if mErr := s.exportRepo.MarkFailed(ctx, td.TaskId, runErr.Error()); mErr != nil {
			return mErr
		}
	}
	return nil
}

// runExport 导出执行主体:列结构 → 分批行 → xlsx → MinIO → SUCCEEDED。
func (s *DatExportService) runExport(ctx context.Context, entity *ent.ExportTask) error {
	cols, err := s.buildColumns(ctx, entity.ActivityCode)
	if err != nil {
		return err
	}
	fileBytes, rowCount, err := s.buildWorkbook(ctx, entity, cols)
	if err != nil {
		return err
	}
	fileName := fmt.Sprintf("检测数据_%s_%s.xlsx", entity.ActivityCode, time.Now().Format("20060102150405"))
	objectKey := fmt.Sprintf("exports/%d/%s", entity.ID, fileName)
	if err = s.putObject(ctx, exportBucket, objectKey, fileBytes); err != nil {
		return err
	}
	if err = s.exportRepo.MarkSucceeded(ctx, entity.ID, uint32(rowCount), exportBucket, objectKey, fileName); err != nil {
		return err
	}
	s.log.Infof("导出任务 %d 完成: rows=%d file=%s", entity.ID, rowCount, fileName)
	return nil
}

// buildColumns 组装列结构(委托公共装配器,与列表 ListColumns 同源)。
func (s *DatExportService) buildColumns(ctx context.Context, activityCode string) (*exportColumns, error) {
	return s.columnAssembler.BuildColumns(ctx, activityCode)
}

// buildWorkbook 分批查询组装 xlsx(流式写,禁全量加载/循环逐条查库)。
func (s *DatExportService) buildWorkbook(ctx context.Context, entity *ent.ExportTask, cols *exportColumns) ([]byte, int, error) {
	f := excelize.NewFile()
	sw, err := f.NewStreamWriter("Sheet1")
	if err != nil {
		return nil, 0, err
	}
	if err = writeHeaderRows(sw, cols); err != nil {
		return nil, 0, err
	}
	merged := mergeActivityFilter(entity.FilterJSON, entity.ActivityCode)
	rowCount, err := s.writeDataRows(ctx, sw, cols, merged)
	if err != nil {
		return nil, 0, err
	}
	if err = sw.Flush(); err != nil {
		return nil, 0, err
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), rowCount, nil
}

// writeDataRows 分批(500/页)查询并写数据行:每页三段批量(subjects/results/answers,禁 N+1)。
func (s *DatExportService) writeDataRows(ctx context.Context, sw *excelize.StreamWriter, cols *exportColumns, mergedQuery string) (int, error) {
	// 过滤键与列表同源剥离(keyword + has_device_file)
	filter, cleaned := extractSubjectFilters(mergedQuery)
	rowIdx, page := 3, uint32(1)
	for {
		subjects, err := s.subjectRepo.ListEntitiesPaged(ctx, &paginationV1.PagingRequest{
			Page:          trans.Ptr(page),
			PageSize:      trans.Ptr(uint32(exportPageSize)),
			OrderBy:       trans.Ptr(`["-created_at"]`),
			FilteringType: &paginationV1.PagingRequest_Query{Query: cleaned},
		}, filter)
		if err != nil {
			return 0, err
		}
		if len(subjects) == 0 {
			break
		}
		if err = s.writePageRows(ctx, sw, cols, subjects, &rowIdx); err != nil {
			return 0, err
		}
		// 尾页判定
		if len(subjects) < exportPageSize {
			break
		}
		page++
	}
	return rowIdx - 3, nil
}

// writePageRows 单页行写入(批量预载该页 results/answers)。
func (s *DatExportService) writePageRows(ctx context.Context, sw *excelize.StreamWriter, cols *exportColumns, subjects []*ent.Subject, rowIdx *int) error {
	ids := make([]uint32, 0, len(subjects))
	for _, sub := range subjects {
		ids = append(ids, sub.ID)
	}
	resultsBy, err := s.resultRepo.MapBySubjectIDs(ctx, ids)
	if err != nil {
		return err
	}
	answersBy, err := s.answerRepo.MapBySubjectIDs(ctx, ids)
	if err != nil {
		return err
	}
	for _, sub := range subjects {
		row := buildExportRow(sub, cols, answersBy[sub.ID], resultsBy[sub.ID])
		cell, _ := excelize.CoordinatesToCellName(1, *rowIdx)
		if err = sw.SetRow(cell, row); err != nil {
			return err
		}
		*rowIdx++
	}
	return nil
}

// writeHeaderRows 两级表头:第一行分组名(横向合并),第二行字段名。
func writeHeaderRows(sw *excelize.StreamWriter, cols *exportColumns) error {
	groupRow := make([]any, 0, cols.totalColumns())
	fieldRow := make([]any, 0, cols.totalColumns())
	type span struct{ from, to int }
	spans := make([]span, 0, len(cols.Groups))
	col := 1
	// 展开分组与字段并记录合并区间
	for _, g := range cols.Groups {
		if len(g.Headers) == 0 {
			continue
		}
		spans = append(spans, span{from: col, to: col + len(g.Headers) - 1})
		for i, h := range g.Headers {
			if i == 0 {
				groupRow = append(groupRow, g.Name)
			} else {
				groupRow = append(groupRow, "")
			}
			fieldRow = append(fieldRow, h)
			col++
		}
	}
	if err := sw.SetRow("A1", groupRow); err != nil {
		return err
	}
	if err := sw.SetRow("A2", fieldRow); err != nil {
		return err
	}
	// 分组横向合并
	for _, sp := range spans {
		if sp.to > sp.from {
			from, _ := excelize.CoordinatesToCellName(sp.from, 1)
			to, _ := excelize.CoordinatesToCellName(sp.to, 1)
			if err := sw.MergeCell(from, to); err != nil {
				return err
			}
		}
	}
	return nil
}

// putObject 产物写入对象存储(桶名解析口径与 DEV 一致)。
func (s *DatExportService) putObject(ctx context.Context, bucket, key string, fileData []byte) error {
	bucketName, objectName := s.mc.ResolveBucketObject(bucket, key)
	if _, err := s.mc.GetClient().PutObject(ctx, bucketName, objectName,
		bytes.NewReader(fileData), int64(len(fileData)),
		minio.PutObjectOptions{ContentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
	); err != nil {
		s.log.Errorf("put export file to minio failed: %s", err.Error())
		return err
	}
	return nil
}

// AsyncExportCleanup dat:export_cleanup 周期任务:清理 30 天前产物(删对象+标记任务行)。
func (s *DatExportService) AsyncExportCleanup(taskType string, _ *task.DatExportCleanupTaskData) error {
	ctx := viewer.NewSystemViewerContext(context.Background())
	cutoff := time.Now().Add(-exportRetention)
	rows, err := s.exportRepo.ListExpiredSucceeded(ctx, cutoff)
	if err != nil {
		return err
	}
	cleaned := 0
	for _, row := range rows {
		// 删除 MinIO 对象(缺失视为已清)
		bucketName, objectName := s.mc.ResolveBucketObject(row.StorageBucket, row.StorageKey)
		if rerr := s.mc.GetClient().RemoveObject(ctx, bucketName, objectName, minio.RemoveObjectOptions{}); rerr != nil {
			s.log.Errorf("[%s] 清理导出产物失败(task=%d): %v", taskType, row.ID, rerr)
			continue
		}
		if merr := s.exportRepo.MarkCleaned(ctx, row.ID); merr != nil {
			s.log.Errorf("[%s] 清理标记失败(task=%d): %v", taskType, row.ID, merr)
			continue
		}
		cleaned++
	}
	s.log.Infof("[%s] 导出产物清理完成: expired=%d cleaned=%d", taskType, len(rows), cleaned)
	return nil
}
