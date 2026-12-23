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
	hearingtestV1 "go-wind-admin/api/gen/go/hearingtest/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/tsttesttype"
)

// TstTestTypeRepo 测试类型仓储(TST-01)。
// 泛型 Repository 10 类型参数(顺序固定,RR-P01 编译阻塞点)。
type TstTestTypeRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper *mapper.CopierMapper[hearingtestV1.TestType, ent.TstTestType]

	repository *entCrud.Repository[
		ent.TstTestTypeQuery, ent.TstTestTypeSelect,
		ent.TstTestTypeCreate, ent.TstTestTypeCreateBulk,
		ent.TstTestTypeUpdate, ent.TstTestTypeUpdateOne,
		ent.TstTestTypeDelete,
		predicate.TstTestType,
		hearingtestV1.TestType, ent.TstTestType,
	]
}

// NewTstTestTypeRepo 构造测试类型仓储并完成 mapper/repository 初始化。
func NewTstTestTypeRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *TstTestTypeRepo {
	repo := &TstTestTypeRepo{
		log:       ctx.NewLoggerHelper("tst/test-type/repo/admin-service"),
		entClient: entClient,
		mapper:    mapper.NewCopierMapper[hearingtestV1.TestType, ent.TstTestType](),
	}
	// 初始化泛型仓储与 converter
	repo.init()
	return repo
}

// init 注册泛型仓储与共享 Time converter(本实体无枚举字段)。
func (r *TstTestTypeRepo) init() {
	r.repository = entCrud.NewRepository[
		ent.TstTestTypeQuery, ent.TstTestTypeSelect,
		ent.TstTestTypeCreate, ent.TstTestTypeCreateBulk,
		ent.TstTestTypeUpdate, ent.TstTestTypeUpdateOne,
		ent.TstTestTypeDelete,
		predicate.TstTestType,
		hearingtestV1.TestType, ent.TstTestType,
	](r.mapper)

	// 共享 Time converter(与既有 repo 一致)
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
}

// Client 暴露底层 ent 客户端(供 service 层开事务 WithTx)。
func (r *TstTestTypeRepo) Client() *ent.Client {
	return r.entClient.Client()
}

// ToDTO 实体转 DTO(供 service 层聚合组装)。
func (r *TstTestTypeRepo) ToDTO(e *ent.TstTestType) *hearingtestV1.TestType {
	return r.mapper.ToDTO(e)
}

// tstTestTypeFuzzyColumns 类型名称/编码做全模糊匹配的字段映射(name、code 均同名列)。
// 背景:前端「类型名称」「类型编码」搜索框以裸键提交,go-crud 默认精确匹配,需改为 ILIKE '%kw%'。
var tstTestTypeFuzzyColumns = []fuzzyColumn{
	{jsonKey: "name", column: tsttesttype.FieldName},
	{jsonKey: "code", column: tsttesttype.FieldCode},
}

// fuzzyBuilder 名称/编码全模糊预处理后,返回叠加了 ILIKE 谓词与泛型 where 谓词的查询构造器。
// 调用方须 defer 调用 restore 复原 req 的 query(保持请求不可变)。err 非空时 builder 不可用。
// 抽取自 Count/List 公共前置逻辑(满足方法行数红线)。
func (r *TstTestTypeRepo) fuzzyBuilder(req *paginationV1.PagingRequest) (builder *ent.TstTestTypeQuery, restore func(), err error) {
	// 全模糊预处理:改写 query 裸键 + 收集 ILIKE 谓词(命中字段已从泛型 EQ 剔除)
	fuzzySelectors, restore := applyFuzzyQuery(req, tstTestTypeFuzzyColumns)
	builder = r.entClient.Client().TstTestType.Query()
	// 叠加模糊谓词到 builder
	if len(fuzzySelectors) != 0 {
		builder.Modify(fuzzySelectors...)
	}
	whereSelectors, _, qErr := r.repository.BuildListSelectorWithPaging(builder, req)
	// 非法 query 解析错误须显式拒绝(对齐 que/problem-tag 范式,禁吞→错误计数)
	if qErr != nil {
		err = adminV1.ErrorBadRequest("invalid query parameter")
		return builder, restore, err
	}
	if len(whereSelectors) != 0 {
		builder.Modify(whereSelectors...)
	}
	return builder, restore, nil
}

// buildFuzzyQueryOnly 仅叠加名称/编码 ILIKE 谓词(供 List:分页/排序交泛型 ListWithPaging 处理,避免 where 重复)。
// 调用方须 defer 调用 restore 复原 req 的 query。
func (r *TstTestTypeRepo) buildFuzzyQueryOnly(req *paginationV1.PagingRequest) (*ent.TstTestTypeQuery, func()) {
	fuzzySelectors, restore := applyFuzzyQuery(req, tstTestTypeFuzzyColumns)
	builder := r.entClient.Client().TstTestType.Query()
	if len(fuzzySelectors) != 0 {
		builder.Modify(fuzzySelectors...)
	}
	return builder, restore
}

// Count 统计测试类型数量(支持名称/编码全模糊)。
func (r *TstTestTypeRepo) Count(ctx context.Context, req *paginationV1.PagingRequest) (*hearingtestV1.CountTestTypeResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 名称/编码全模糊预处理 + 泛型 where 叠加
	builder, restore, err := r.fuzzyBuilder(req)
	defer restore()
	if err != nil {
		return nil, err
	}
	count, err := builder.Count(ctx)
	if err != nil {
		r.log.Errorf("query test type count failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query test type count failed")
	}
	return &hearingtestV1.CountTestTypeResponse{Total: int64(count)}, nil
}

// List 分页查询测试类型列表(支持名称/编码全模糊;条目计数由 service 层经 CountByTypeIDs 聚合回填)。
func (r *TstTestTypeRepo) List(ctx context.Context, req *paginationV1.PagingRequest) (*hearingtestV1.ListTestTypeResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 复用模糊谓词(分页用 builder.Clone,不重复叠加 where)
	builder, restore := r.buildFuzzyQueryOnly(req)
	defer restore()
	// 复用泛型分页查询(含 field_mask 列投影)
	ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
	if err != nil {
		return nil, err
	}
	if ret == nil {
		return &hearingtestV1.ListTestTypeResponse{Total: 0, Items: nil}, nil
	}
	return &hearingtestV1.ListTestTypeResponse{Total: ret.Total, Items: ret.Items}, nil
}

// IsExist 判断测试类型是否存在。
func (r *TstTestTypeRepo) IsExist(ctx context.Context, id uint32) (bool, error) {
	exist, err := r.entClient.Client().TstTestType.Query().
		Where(tsttesttype.IDEQ(id)).
		Exist(ctx)
	if err != nil {
		r.log.Errorf("query test type exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// IsCodeExist 判断类型编码是否已存在(租户内,创建前置查重)。
func (r *TstTestTypeRepo) IsCodeExist(ctx context.Context, code string) (bool, error) {
	exist, err := r.entClient.Client().TstTestType.Query().
		Where(tsttesttype.CodeEQ(code)).
		Exist(ctx)
	if err != nil {
		r.log.Errorf("query test type code exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// IsNameExist 判断类型名称是否已存在(租户内,排除自身)。
func (r *TstTestTypeRepo) IsNameExist(ctx context.Context, name string, excludeID uint32) (bool, error) {
	builder := r.entClient.Client().TstTestType.Query().
		Where(tsttesttype.NameEQ(name))
	// 更新场景排除自身
	if excludeID > 0 {
		builder.Where(tsttesttype.IDNEQ(excludeID))
	}
	exist, err := builder.Exist(ctx)
	if err != nil {
		r.log.Errorf("query test type name exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// Get 查询测试类型详情(支持 view_mask 列投影)。
func (r *TstTestTypeRepo) Get(ctx context.Context, req *hearingtestV1.GetTestTypeRequest) (*hearingtestV1.TestType, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().TstTestType.Query()
	// 按 oneof query_by 组装条件
	var whereCond []func(s *sql.Selector)
	switch req.QueryBy.(type) {
	default:
	case *hearingtestV1.GetTestTypeRequest_Id:
		whereCond = append(whereCond, tsttesttype.IDEQ(req.GetId()))
	}
	return r.repository.Get(ctx, builder, req.GetViewMask(), whereCond...)
}

// GetByIDs 按 ID 列表批量查询类型实体(供组合详情类型分组等聚合,避免 N+1)。
func (r *TstTestTypeRepo) GetByIDs(ctx context.Context, ids []uint32) ([]*ent.TstTestType, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	entities, err := r.entClient.Client().TstTestType.Query().
		Where(tsttesttype.IDIn(ids...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query test types by ids failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query data failed")
	}
	return entities, nil
}

// GetByCodes 按编码批量查询类型实体(预置种子幂等判存/取 ID,单次 IN 查询)。
func (r *TstTestTypeRepo) GetByCodes(ctx context.Context, codes []string) ([]*ent.TstTestType, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	entities, err := r.entClient.Client().TstTestType.Query().
		Where(tsttesttype.CodeIn(codes...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query test types by codes failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query data failed")
	}
	return entities, nil
}

// GetOneForUpdate 事务内按 ID 加行锁取类型(引用态守卫防 TOCTOU)。
func (r *TstTestTypeRepo) GetOneForUpdate(ctx context.Context, tx *ent.Tx, id uint32) (*ent.TstTestType, error) {
	entity, err := tx.TstTestType.Query().
		Where(tsttesttype.IDEQ(id)).
		ForUpdate().
		Only(ctx)
	if err != nil {
		// 不存在与查询失败区分交由调用方(ent.IsNotFound)
		return nil, err
	}
	return entity, nil
}

// applyCreateFields 公共创建字段映射(DRY:Create 与种子复用)。
func (r *TstTestTypeRepo) applyCreateFields(builder *ent.TstTestTypeCreate, data *hearingtestV1.TestType) {
	builder.SetName(data.GetName()).
		SetCode(data.GetCode()).
		SetNillableDescription(data.Description).
		SetNillableIsPreset(data.IsPreset).
		SetNillableSortOrder(data.SortOrder).
		SetNillableIsEnabled(data.IsEnabled).
		SetNillableCreatedBy(data.CreatedBy).
		SetCreatedAt(time.Now())
	// 显式指定 ID(导入场景)
	if data.Id != nil {
		builder.SetID(data.GetId())
	}
}

// Create 创建测试类型。
func (r *TstTestTypeRepo) Create(ctx context.Context, req *hearingtestV1.CreateTestTypeRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().TstTestType.Create()
	r.applyCreateFields(builder, req.Data)
	if err := builder.Exec(ctx); err != nil {
		r.log.Errorf("insert test type failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("insert test type failed")
	}
	return nil
}

// applyUpdateSetter 公共更新字段映射(code/is_preset 为 Immutable,更新构造器无对应 setter)。
func (r *TstTestTypeRepo) applyUpdateSetter(builder *ent.TstTestTypeUpdate, dto *hearingtestV1.TestType) {
	builder.
		SetNillableName(dto.Name).
		SetNillableDescription(dto.Description).
		SetNillableSortOrder(dto.SortOrder).
		SetNillableIsEnabled(dto.IsEnabled).
		SetNillableUpdatedBy(dto.UpdatedBy).
		SetUpdatedAt(time.Now())
}

// Update 更新测试类型(泛型 UpdateX 支持 update_mask;守卫在 service 层)。
func (r *TstTestTypeRepo) Update(ctx context.Context, req *hearingtestV1.UpdateTestTypeRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetId() == 0 {
		return adminV1.ErrorBadRequest("id is required")
	}
	builder := r.entClient.Client().TstTestType.Update()
	// 复用泛型更新(含字段掩码 + 公共 setter)
	return r.repository.UpdateX(ctx, builder, req.Data, req.GetUpdateMask(),
		func(dto *hearingtestV1.TestType) { r.applyUpdateSetter(builder, dto) },
		func(s *sql.Selector) {
			s.Where(sql.EQ(tsttesttype.FieldID, req.GetId()))
		},
	)
}

// UpdateWithTx 在指定事务内更新类型(供守卫复用同一 tx,关闭 TOCTOU)。
func (r *TstTestTypeRepo) UpdateWithTx(ctx context.Context, tx *ent.Tx, req *hearingtestV1.UpdateTestTypeRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetId() == 0 {
		return adminV1.ErrorBadRequest("id is required")
	}
	builder := tx.TstTestType.Update()
	// 复用泛型更新(事务内 builder + 公共 setter)
	return r.repository.UpdateX(ctx, builder, req.Data, req.GetUpdateMask(),
		func(dto *hearingtestV1.TestType) { r.applyUpdateSetter(builder, dto) },
		func(s *sql.Selector) {
			s.Where(sql.EQ(tsttesttype.FieldID, req.GetId()))
		},
	)
}

// BatchDeleteWithTx 在指定事务内批量删除类型(供引用守卫整批原子删除)。
func (r *TstTestTypeRepo) BatchDeleteWithTx(ctx context.Context, tx *ent.Tx, ids []uint32) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := tx.TstTestType.Delete().Where(tsttesttype.IDIn(ids...)).Exec(ctx); err != nil {
		r.log.Errorf("batch delete test types with tx failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("batch delete test types failed")
	}
	return nil
}
