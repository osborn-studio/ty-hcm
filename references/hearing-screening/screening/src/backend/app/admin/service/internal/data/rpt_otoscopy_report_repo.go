package data

import (
	"context"

	"github.com/go-kratos/kratos/v2/log"
	entCrud "github.com/tx7do/go-crud/entgo"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	entotoscopy "go-wind-admin/app/admin/service/internal/data/ent/rptotoscopyreport"
)

// RptOtoscopyReportRepo 耳镜 PDF 报告存档仓储(计划 203834 任务 0007)。
// 一个受试记录允许多份存档(重传不覆盖,保留留痕),读取一律按 created_at 倒序取最新。
type RptOtoscopyReportRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper
}

// NewRptOtoscopyReportRepo 构造耳镜 PDF 存档仓储。
func NewRptOtoscopyReportRepo(
	ctx *bootstrap.Context,
	entClient *entCrud.EntClient[*ent.Client],
) *RptOtoscopyReportRepo {
	return &RptOtoscopyReportRepo{
		entClient: entClient,
		log:       ctx.NewLoggerHelper("repo/rpt-otoscopy-report"),
	}
}

// Create 落一条存档记录(对象已写入 OSS 后调用)。
func (r *RptOtoscopyReportRepo) Create(ctx context.Context, e *ent.RptOtoscopyReport) (*ent.RptOtoscopyReport, error) {
	// 入口校验
	if e == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	created, err := r.entClient.Client().RptOtoscopyReport.Create().
		SetSubjectID(e.SubjectID).
		SetBucket(e.Bucket).
		SetObjectKey(e.ObjectKey).
		SetFileName(e.FileName).
		SetFileSize(e.FileSize).
		SetPageCount(e.PageCount).
		SetUploadedBy(e.UploadedBy).
		SetNillableTenantID(e.TenantID).
		Save(ctx)
	if err != nil {
		r.log.Errorf("insert otoscopy report failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("耳镜报告存档失败")
	}
	return created, nil
}

// GetLatestBySubjectID 取某受试记录最新一份存档;无记录返回 (nil, nil)——
// 报告生成时据此静默跳过合并(未上传耳镜不是异常,任务 0008 降级矩阵)。
func (r *RptOtoscopyReportRepo) GetLatestBySubjectID(ctx context.Context, subjectID uint32) (*ent.RptOtoscopyReport, error) {
	// 入口校验
	if subjectID == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	entity, err := r.entClient.Client().RptOtoscopyReport.Query().
		Where(entotoscopy.SubjectIDEQ(subjectID)).
		Order(ent.Desc(entotoscopy.FieldCreatedAt), ent.Desc(entotoscopy.FieldID)).
		First(ctx)
	if err != nil {
		// 无存档是正常态,不作为错误
		if ent.IsNotFound(err) {
			return nil, nil
		}
		r.log.Errorf("query latest otoscopy report failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("查询耳镜报告失败")
	}
	return entity, nil
}

// ListBySubjectID 取某受试记录全部存档(时间倒序),供医生端历史列表展示。
func (r *RptOtoscopyReportRepo) ListBySubjectID(ctx context.Context, subjectID uint32) ([]*ent.RptOtoscopyReport, error) {
	// 入口校验
	if subjectID == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	items, err := r.entClient.Client().RptOtoscopyReport.Query().
		Where(entotoscopy.SubjectIDEQ(subjectID)).
		Order(ent.Desc(entotoscopy.FieldCreatedAt), ent.Desc(entotoscopy.FieldID)).
		All(ctx)
	if err != nil {
		r.log.Errorf("list otoscopy reports failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("查询耳镜报告列表失败")
	}
	return items, nil
}

// GetByID 按存档 ID 取记录（未命中返回 (nil, nil)，由 service 转 404）。
func (r *RptOtoscopyReportRepo) GetByID(ctx context.Context, id uint32) (*ent.RptOtoscopyReport, error) {
	// 入口校验
	if id == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	entity, err := r.entClient.Client().RptOtoscopyReport.Query().
		Where(entotoscopy.IDEQ(id)).
		Only(ctx)
	if err != nil {
		// 未命中不是错误，交由 service 决定语义
		if ent.IsNotFound(err) {
			return nil, nil
		}
		r.log.Errorf("query otoscopy report by id failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("查询耳镜报告失败")
	}
	return entity, nil
}
