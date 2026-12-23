package data

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	entCrud "github.com/tx7do/go-crud/entgo"

	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	screeningV1 "go-wind-admin/api/gen/go/screening/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/exporttask"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// ExportTaskRepo 检测数据导出任务仓储(计划 220945 任务 0003)。
// 读路径走 go-crud 泛型(分页/掩码);写路径 bespoke(状态机式流转 claim/succeed/fail/clean)。
// ⚠️ worker(Asynq)上下文无 viewer:调用方须包 SystemViewer ctx(privacy 缺 viewer 即拒)。
type ExportTaskRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper          *mapper.CopierMapper[screeningV1.ExportTask, ent.ExportTask]
	statusConverter *mapper.EnumTypeConverter[screeningV1.ExportStatus, exporttask.Status]
	repository      *entCrud.Repository[
		ent.ExportTaskQuery, ent.ExportTaskSelect,
		ent.ExportTaskCreate, ent.ExportTaskCreateBulk,
		ent.ExportTaskUpdate, ent.ExportTaskUpdateOne,
		ent.ExportTaskDelete,
		predicate.ExportTask,
		screeningV1.ExportTask, ent.ExportTask,
	]
}

// NewExportTaskRepo 构造导出任务仓储。
func NewExportTaskRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *ExportTaskRepo {
	r := &ExportTaskRepo{
		log:       ctx.NewLoggerHelper("dat/export-task/repo"),
		entClient: entClient,
		mapper:    mapper.NewCopierMapper[screeningV1.ExportTask, ent.ExportTask](),
		// 任务状态枚举转换器
		statusConverter: mapper.NewEnumTypeConverter[screeningV1.ExportStatus, exporttask.Status](
			screeningV1.ExportStatus_name,
			screeningV1.ExportStatus_value,
		),
	}
	r.repository = entCrud.NewRepository[
		ent.ExportTaskQuery, ent.ExportTaskSelect,
		ent.ExportTaskCreate, ent.ExportTaskCreateBulk,
		ent.ExportTaskUpdate, ent.ExportTaskUpdateOne,
		ent.ExportTaskDelete,
		predicate.ExportTask,
		screeningV1.ExportTask, ent.ExportTask,
	](r.mapper)
	r.init()
	return r
}

// init 注册类型转换器(时间必备 + 枚举走共享助手,RR-MAP-01)。
func (r *ExportTaskRepo) init() {
	// 共享 Time converter
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	// status 枚举 converter(enumConverterPairs 覆盖值型↔指针全组合)
	r.mapper.AppendConverters(enumConverterPairs(r.statusConverter))
}

// List 分页查询导出任务(强制限定归属人=creatorID,列表仅见本人任务)。
func (r *ExportTaskRepo) List(ctx context.Context, req *paginationV1.PagingRequest, creatorID uint32) (*screeningV1.ListExportTaskResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 归属人前置过滤(在分页条件之前固定注入)
	builder := r.entClient.Client().ExportTask.Query().
		Where(exporttask.CreatedByEQ(creatorID))
	ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
	if err != nil {
		r.log.Errorf("list export tasks failed: %s", err.Error())
		return nil, err
	}
	if ret == nil {
		return &screeningV1.ListExportTaskResponse{Total: 0, Items: nil}, nil
	}
	return &screeningV1.ListExportTaskResponse{Total: ret.Total, Items: ret.Items}, nil
}

// Get 查询任务详情 DTO(归属校验在 service 层做,repo 只查)。
func (r *ExportTaskRepo) Get(ctx context.Context, req *screeningV1.GetExportTaskRequest) (*screeningV1.ExportTask, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().ExportTask.Query()
	var whereCond []func(s *sql.Selector)
	// 按 ID 查询
	switch req.QueryBy.(type) {
	default:
	case *screeningV1.GetExportTaskRequest_Id:
		whereCond = append(whereCond, func(s *sql.Selector) {
			s.Where(sql.EQ(exporttask.FieldID, req.GetId()))
		})
	}
	dto, err := r.repository.Get(ctx, builder, req.GetViewMask(), whereCond...)
	if err != nil {
		return nil, err
	}
	return dto, nil
}

// GetEntity 按 ID 取任务实体(worker 执行/下载授权用;未命中返回 (nil,nil))。
func (r *ExportTaskRepo) GetEntity(ctx context.Context, id uint32) (*ent.ExportTask, error) {
	row, err := r.entClient.Client().ExportTask.Query().
		Where(exporttask.IDEQ(id)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		r.log.Errorf("get export task failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query export task failed")
	}
	return row, nil
}

// CountActive 统计用户进行中任务数(PENDING/RUNNING;"进行中≤2"预检)。
func (r *ExportTaskRepo) CountActive(ctx context.Context, creatorID uint32) (int, error) {
	n, err := r.entClient.Client().ExportTask.Query().
		Where(
			exporttask.CreatedByEQ(creatorID),
			exporttask.StatusIn(exporttask.StatusPending, exporttask.StatusRunning),
		).
		Count(ctx)
	if err != nil {
		r.log.Errorf("count active export tasks failed: %s", err.Error())
		return 0, adminV1.ErrorInternalServerError("count export tasks failed")
	}
	return n, nil
}

// CreateTask 新建导出任务行(PENDING;filter_json 经 nillableJSON 归一,RR-JSON-01)。
func (r *ExportTaskRepo) CreateTask(
	ctx context.Context,
	activityCode string, filterJSON *string, tenantID, operator *uint32,
) (uint32, error) {
	// 显式时间戳(TimeAt 无默认值)
	now := time.Now()
	row, err := r.entClient.Client().ExportTask.Create().
		SetActivityCode(activityCode).
		SetNillableFilterJSON(nillableJSON(filterJSON)).
		SetStatus(exporttask.StatusPending).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetNillableTenantID(tenantID).
		SetNillableCreatedBy(operator).
		SetNillableUpdatedBy(operator).
		Save(ctx)
	if err != nil {
		r.log.Errorf("create export task failed: %s", err.Error())
		return 0, adminV1.ErrorInternalServerError("create export task failed")
	}
	return row.ID, nil
}

// MarkRunning 认领任务(条件流转 PENDING→RUNNING;rows=0 表示已被认领/终态,worker 幂等跳过)。
func (r *ExportTaskRepo) MarkRunning(ctx context.Context, id uint32) (bool, error) {
	rows, err := r.entClient.Client().ExportTask.Update().
		Where(exporttask.IDEQ(id), exporttask.StatusEQ(exporttask.StatusPending)).
		SetStatus(exporttask.StatusRunning).
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		r.log.Errorf("mark export task running failed: %s", err.Error())
		return false, err
	}
	return rows > 0, nil
}

// MarkSucceeded 成功收尾(行数/产物位置/文件名/完成时间)。
func (r *ExportTaskRepo) MarkSucceeded(ctx context.Context, id, rowCount uint32, bucket, key, fileName string) error {
	now := time.Now()
	if err := r.entClient.Client().ExportTask.UpdateOneID(id).
		SetStatus(exporttask.StatusSucceeded).
		SetRowCount(rowCount).
		SetStorageBucket(bucket).
		SetStorageKey(key).
		SetFileName(fileName).
		SetFinishedAt(now).
		SetUpdatedAt(now).
		Exec(ctx); err != nil {
		r.log.Errorf("mark export task succeeded failed: %s", err.Error())
		return err
	}
	return nil
}

// MarkFailed 失败收尾(可读原因,截断防超列宽;支持重新发起)。
func (r *ExportTaskRepo) MarkFailed(ctx context.Context, id uint32, msg string) error {
	// 截断至列宽上限
	if len(msg) > 2000 {
		msg = msg[:2000]
	}
	now := time.Now()
	if err := r.entClient.Client().ExportTask.UpdateOneID(id).
		SetStatus(exporttask.StatusFailed).
		SetErrorMessage(msg).
		SetFinishedAt(now).
		SetUpdatedAt(now).
		Exec(ctx); err != nil {
		r.log.Errorf("mark export task failed failed: %s", err.Error())
		return err
	}
	return nil
}

// ListExpiredSucceeded 查询超期成功任务(30 天清理:finished_at<cutoff 且产物未清)。
func (r *ExportTaskRepo) ListExpiredSucceeded(ctx context.Context, cutoff time.Time) ([]*ent.ExportTask, error) {
	rows, err := r.entClient.Client().ExportTask.Query().
		Where(
			exporttask.StatusEQ(exporttask.StatusSucceeded),
			exporttask.FinishedAtLT(cutoff),
			exporttask.StorageKeyNEQ(""),
		).
		All(ctx)
	if err != nil {
		r.log.Errorf("list expired export tasks failed: %s", err.Error())
		return nil, err
	}
	return rows, nil
}

// MarkCleaned 清理收尾(清空产物位置;状态保持 SUCCEEDED,下载入口按 storage_key 空判过期)。
func (r *ExportTaskRepo) MarkCleaned(ctx context.Context, id uint32) error {
	if err := r.entClient.Client().ExportTask.UpdateOneID(id).
		SetStorageBucket("").
		SetStorageKey("").
		SetUpdatedAt(time.Now()).
		Exec(ctx); err != nil {
		r.log.Errorf("mark export task cleaned failed: %s", err.Error())
		return err
	}
	return nil
}
