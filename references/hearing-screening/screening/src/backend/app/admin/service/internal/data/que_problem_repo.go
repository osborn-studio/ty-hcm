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
	questionnaireV1 "go-wind-admin/api/gen/go/questionnaire/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/problem"
)

// ProblemRepo 问题库仓储(QUE-01)。
// 泛型 Repository 10 类型参数(顺序固定,RR-P01 编译阻塞点)。
type ProblemRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper                *mapper.CopierMapper[questionnaireV1.Problem, ent.Problem]
	questionTypeConverter *mapper.EnumTypeConverter[questionnaireV1.QuestionType, problem.QuestionType]

	repository *entCrud.Repository[
		ent.ProblemQuery, ent.ProblemSelect,
		ent.ProblemCreate, ent.ProblemCreateBulk,
		ent.ProblemUpdate, ent.ProblemUpdateOne,
		ent.ProblemDelete,
		predicate.Problem,
		questionnaireV1.Problem, ent.Problem,
	]
}

// NewProblemRepo 构造问题库仓储并完成 mapper/converter/repository 初始化。
func NewProblemRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *ProblemRepo {
	repo := &ProblemRepo{
		log:       ctx.NewLoggerHelper("que/problem/repo/admin-service"),
		entClient: entClient,
		mapper:    mapper.NewCopierMapper[questionnaireV1.Problem, ent.Problem](),
		// 题型枚举转换器(question_type 字段)
		questionTypeConverter: mapper.NewEnumTypeConverter[questionnaireV1.QuestionType, problem.QuestionType](
			questionnaireV1.QuestionType_name,
			questionnaireV1.QuestionType_value,
		),
	}
	// 初始化泛型仓储与 converter
	repo.init()
	return repo
}

// init 注册泛型仓储与共享 Time + question_type enum converter。
func (r *ProblemRepo) init() {
	r.repository = entCrud.NewRepository[
		ent.ProblemQuery, ent.ProblemSelect,
		ent.ProblemCreate, ent.ProblemCreateBulk,
		ent.ProblemUpdate, ent.ProblemUpdateOne,
		ent.ProblemDelete,
		predicate.Problem,
		questionnaireV1.Problem, ent.Problem,
	](r.mapper)

	// 共享 Time converter(与既有 38 repo 一致,registry 幂等)
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	// 题型枚举 converter(用共享助手 enumConverterPairs 覆盖值型↔指针全组合,修复 RR-MAP-01:
	// 旧 NewConverterPair 仅注册指针↔指针,经 List/Get 枚举值丢失返回 null)
	r.mapper.AppendConverters(enumConverterPairs(r.questionTypeConverter))
}

// Count 统计问题数量。
func (r *ProblemRepo) Count(ctx context.Context, req *paginationV1.PagingRequest) (*questionnaireV1.CountProblemResponse, error) {
	builder := r.entClient.Client().Problem.Query()
	// 解析分页条件为查询过滤
	whereSelectors, _, err := r.repository.BuildListSelectorWithPaging(builder, req)
	// 非法 query 解析错误须显式拒绝(对齐 dict_entry_repo 范式,禁吞→错误计数)
	if err != nil {
		return nil, adminV1.ErrorBadRequest("invalid query parameter")
	}
	if len(whereSelectors) != 0 {
		builder.Modify(whereSelectors...)
	}
	count, err := builder.Count(ctx)
	if err != nil {
		r.log.Errorf("query problem count failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query problem count failed")
	}
	return &questionnaireV1.CountProblemResponse{Total: int64(count)}, nil
}

// List 分页查询问题列表。
func (r *ProblemRepo) List(ctx context.Context, req *paginationV1.PagingRequest) (*questionnaireV1.ListProblemResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().Problem.Query()
	// 复用泛型分页查询(含 field_mask 列投影)
	ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
	if err != nil {
		return nil, err
	}
	if ret == nil {
		return &questionnaireV1.ListProblemResponse{Total: 0, Items: nil}, nil
	}
	return &questionnaireV1.ListProblemResponse{Total: ret.Total, Items: ret.Items}, nil
}

// IsExist 判断问题是否存在。
func (r *ProblemRepo) IsExist(ctx context.Context, id uint32) (bool, error) {
	exist, err := r.entClient.Client().Problem.Query().
		Where(problem.IDEQ(id)).
		Exist(ctx)
	if err != nil {
		r.log.Errorf("query problem exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// Get 查询问题详情(支持 view_mask 列投影)。
func (r *ProblemRepo) Get(ctx context.Context, req *questionnaireV1.GetProblemRequest) (*questionnaireV1.Problem, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().Problem.Query()
	// 按 oneof query_by 组装条件
	var whereCond []func(s *sql.Selector)
	switch req.QueryBy.(type) {
	default:
	case *questionnaireV1.GetProblemRequest_Id:
		whereCond = append(whereCond, problem.IDEQ(req.GetId()))
	}
	return r.repository.Get(ctx, builder, req.GetViewMask(), whereCond...)
}

// Create 创建问题(锚点字段首次写入)。
func (r *ProblemRepo) Create(ctx context.Context, req *questionnaireV1.CreateProblemRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if err := r.newProblemCreate(req.Data).Exec(ctx); err != nil {
		r.log.Errorf("insert problem failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("insert problem failed")
	}
	return nil
}

// applyProblemCreateFields 公共创建字段映射(DRY:newProblemCreate 与 CreateInTx 复用)。
func (r *ProblemRepo) applyProblemCreateFields(builder *ent.ProblemCreate, data *questionnaireV1.Problem) {
	builder.SetTitle(data.GetTitle()).
		SetNillableQuestionType(r.questionTypeConverter.ToEntity(data.QuestionType)).
		SetNillableConfig(data.Config).
		SetNillableReferenceFileUrls(data.ReferenceFileUrls).
		SetNillableRemark(data.Remark).
		SetNillableSortOrder(data.SortOrder).
		SetNillableIsEnabled(data.IsEnabled).
		SetNillableCreatedBy(data.CreatedBy).
		SetCreatedAt(time.Now())
	// 选项列表(仅 SINGLE/MULTIPLE,JSON)
	if len(data.GetOptions()) > 0 {
		builder.SetOptions(data.GetOptions())
	}
	// 显式指定 ID(导入场景)
	if data.Id != nil {
		builder.SetID(data.GetId())
	}
}

// newProblemCreate 组装问题创建构造器(客户端连接)。
func (r *ProblemRepo) newProblemCreate(data *questionnaireV1.Problem) *ent.ProblemCreate {
	builder := r.entClient.Client().Problem.Create()
	r.applyProblemCreateFields(builder, data)
	return builder
}

// CreateInTx 在指定事务内创建并返回实体(含自增 ID,供 Create 同事务打标签 QUE-03)。
func (r *ProblemRepo) CreateInTx(ctx context.Context, tx *ent.Tx, data *questionnaireV1.Problem) (*ent.Problem, error) {
	if data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := tx.Problem.Create()
	r.applyProblemCreateFields(builder, data)
	entity, err := builder.Save(ctx)
	if err != nil {
		r.log.Errorf("create problem(tx) failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("create problem failed")
	}
	return entity, nil
}

// BatchCreate 批量创建问题。
func (r *ProblemRepo) BatchCreate(ctx context.Context, list []*questionnaireV1.Problem) error {
	if len(list) == 0 {
		return nil
	}
	bulk := make([]*ent.ProblemCreate, 0, len(list))
	for _, dto := range list {
		bulk = append(bulk, r.newProblemCreate(dto))
	}
	if err := r.entClient.Client().Problem.CreateBulk(bulk...).Exec(ctx); err != nil {
		r.log.Errorf("batch insert problems failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("batch insert problems failed")
	}
	return nil
}

// applyUpdateSetter 公共更新字段映射(DRY:Update 与 UpdateWithTx 复用)。
func (r *ProblemRepo) applyUpdateSetter(builder *ent.ProblemUpdate, dto *questionnaireV1.Problem) {
	builder.
		SetNillableTitle(dto.Title).
		SetNillableQuestionType(r.questionTypeConverter.ToEntity(dto.QuestionType)).
		SetNillableConfig(dto.Config).
		SetNillableReferenceFileUrls(dto.ReferenceFileUrls).
		SetNillableRemark(dto.Remark).
		SetNillableSortOrder(dto.SortOrder).
		SetNillableIsEnabled(dto.IsEnabled).
		SetNillableUpdatedBy(dto.UpdatedBy).
		SetUpdatedAt(time.Now())
	// 选项列表覆盖(锚点字段,引用态守卫在 service 层)
	if dto.Options != nil {
		builder.SetOptions(dto.GetOptions())
	}
}

// Update 更新问题(泛型 UpdateX 支持 update_mask + allow_missing upsert)。
func (r *ProblemRepo) Update(ctx context.Context, req *questionnaireV1.UpdateProblemRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetId() == 0 {
		return adminV1.ErrorBadRequest("id is required")
	}
	// allow_missing:不存在则创建
	if req.GetAllowMissing() {
		exist, err := r.IsExist(ctx, req.GetId())
		if err != nil {
			return err
		}
		if !exist {
			createReq := &questionnaireV1.CreateProblemRequest{Data: req.Data}
			createReq.Data.CreatedBy = createReq.Data.UpdatedBy
			createReq.Data.UpdatedBy = nil
			return r.Create(ctx, createReq)
		}
	}
	builder := r.entClient.Client().Debug().Problem.Update()
	// 复用泛型更新(含字段掩码 + 公共 setter)
	return r.repository.UpdateX(ctx, builder, req.Data, req.GetUpdateMask(),
		func(dto *questionnaireV1.Problem) { r.applyUpdateSetter(builder, dto) },
		func(s *sql.Selector) {
			s.Where(sql.EQ(problem.FieldID, req.GetId()))
		},
	)
}

// Client 暴露底层 ent 客户端(供 service 层开事务 WithTx)。
func (r *ProblemRepo) Client() *ent.Client {
	return r.entClient.Client()
}

// UpdateWithTx 在指定事务内更新问题(供引用态守卫复用同一 tx,关闭 TOCTOU)。
func (r *ProblemRepo) UpdateWithTx(ctx context.Context, tx *ent.Tx, req *questionnaireV1.UpdateProblemRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetId() == 0 {
		return adminV1.ErrorBadRequest("id is required")
	}
	builder := tx.Problem.Update()
	// 复用泛型更新(事务内 builder + 公共 setter)
	return r.repository.UpdateX(ctx, builder, req.Data, req.GetUpdateMask(),
		func(dto *questionnaireV1.Problem) { r.applyUpdateSetter(builder, dto) },
		func(s *sql.Selector) {
			s.Where(sql.EQ(problem.FieldID, req.GetId()))
		},
	)
}

// BatchDeleteWithTx 在指定事务内批量删除问题(供引用态守卫整批原子删除)。
func (r *ProblemRepo) BatchDeleteWithTx(ctx context.Context, tx *ent.Tx, ids []uint32) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := tx.Problem.Delete().Where(problem.IDIn(ids...)).Exec(ctx); err != nil {
		r.log.Errorf("batch delete problems with tx failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("batch delete problems failed")
	}
	return nil
}

// Delete 批量删除问题(引用态守卫在 service 层事务内做)。
func (r *ProblemRepo) Delete(ctx context.Context, req *questionnaireV1.DeleteProblemRequest) error {
	if req == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	return r.BatchDelete(ctx, req.GetIds())
}

// BatchDelete 批量删除问题(泛型不提供,手写;引用态守卫在 service 层事务内做)。
func (r *ProblemRepo) BatchDelete(ctx context.Context, ids []uint32) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.entClient.Client().Problem.Delete().
		Where(problem.IDIn(ids...)).
		Exec(ctx)
	if err != nil {
		r.log.Errorf("batch delete problems failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("batch delete problems failed")
	}
	return nil
}

// Truncate 清空问题表(仅种子/维护场景)。
func (r *ProblemRepo) Truncate(ctx context.Context) error {
	if _, err := r.entClient.Client().Problem.Delete().Exec(ctx); err != nil {
		r.log.Errorf("failed to truncate problems table: %s", err.Error())
		return adminV1.ErrorInternalServerError("truncate failed")
	}
	return nil
}

// GetByIDs 按 ID 列表批量查询问题(供聚合避免 N+1)。
func (r *ProblemRepo) GetByIDs(ctx context.Context, ids []uint32) ([]*questionnaireV1.Problem, error) {
	if len(ids) == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	entities, err := r.entClient.Client().Problem.Query().
		Where(problem.IDIn(ids...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query problems by ids failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query data failed")
	}
	// 批量转 DTO
	dtos := make([]*questionnaireV1.Problem, 0, len(entities))
	for _, e := range entities {
		dtos = append(dtos, r.mapper.ToDTO(e))
	}
	return dtos, nil
}
