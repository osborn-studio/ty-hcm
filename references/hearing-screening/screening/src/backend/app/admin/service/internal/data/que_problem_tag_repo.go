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
	"go-wind-admin/app/admin/service/internal/data/ent/problemtag"
	"go-wind-admin/app/admin/service/internal/data/ent/problemtagrelation"
)

// ProblemTagRepo 问题标签仓储(QUE-03)。
type ProblemTagRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper     *mapper.CopierMapper[questionnaireV1.ProblemTag, ent.ProblemTag]
	repository *entCrud.Repository[
		ent.ProblemTagQuery, ent.ProblemTagSelect,
		ent.ProblemTagCreate, ent.ProblemTagCreateBulk,
		ent.ProblemTagUpdate, ent.ProblemTagUpdateOne,
		ent.ProblemTagDelete,
		predicate.ProblemTag,
		questionnaireV1.ProblemTag, ent.ProblemTag,
	]
}

// NewProblemTagRepo 构造问题标签仓储。
func NewProblemTagRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *ProblemTagRepo {
	repo := &ProblemTagRepo{
		log:       ctx.NewLoggerHelper("que/problem-tag/repo/admin-service"),
		entClient: entClient,
		mapper:    mapper.NewCopierMapper[questionnaireV1.ProblemTag, ent.ProblemTag](),
	}
	repo.init()
	return repo
}

// init 注册泛型仓储与共享 Time converter(标签无 enum 字段)。
func (r *ProblemTagRepo) init() {
	r.repository = entCrud.NewRepository[
		ent.ProblemTagQuery, ent.ProblemTagSelect,
		ent.ProblemTagCreate, ent.ProblemTagCreateBulk,
		ent.ProblemTagUpdate, ent.ProblemTagUpdateOne,
		ent.ProblemTagDelete,
		predicate.ProblemTag,
		questionnaireV1.ProblemTag, ent.ProblemTag,
	](r.mapper)
	// 共享 Time converter
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
}

// problemTagFuzzyColumns 标签名称/编码做全模糊匹配的字段映射(name、code 均同名列)。
var problemTagFuzzyColumns = []fuzzyColumn{
	{jsonKey: "name", column: problemtag.FieldName},
	{jsonKey: "code", column: problemtag.FieldCode},
}

// fuzzyBuilder 名称/编码全模糊预处理后,返回叠加了 ILIKE 谓词与泛型 where 谓词的查询构造器。
// 调用方须 defer 调用 restore 复原 req 的 query(保持请求不可变)。err 非空时 builder 不可用。
// 抽取自 Count/List 公共前置逻辑(满足方法行数红线)。
func (r *ProblemTagRepo) fuzzyBuilder(req *paginationV1.PagingRequest) (builder *ent.ProblemTagQuery, restore func(), err error) {
	// 全模糊预处理:改写 query 裸键 + 收集 ILIKE 谓词(命中字段已从泛型 EQ 剔除)
	fuzzySelectors, restore := applyFuzzyQuery(req, problemTagFuzzyColumns)
	builder = r.entClient.Client().ProblemTag.Query()
	// 叠加模糊谓词到 builder
	if len(fuzzySelectors) != 0 {
		builder.Modify(fuzzySelectors...)
	}
	whereSelectors, _, qErr := r.repository.BuildListSelectorWithPaging(builder, req)
	// 非法 query 解析错误须显式拒绝(对齐 dict_entry_repo 范式,禁吞→错误计数)
	if qErr != nil {
		err = adminV1.ErrorBadRequest("invalid query parameter")
		return builder, restore, err
	}
	if len(whereSelectors) != 0 {
		builder.Modify(whereSelectors...)
	}
	return builder, restore, nil
}

// Count 统计标签数量。
func (r *ProblemTagRepo) Count(ctx context.Context, req *paginationV1.PagingRequest) (*questionnaireV1.CountProblemTagResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder, restore, err := r.fuzzyBuilder(req)
	defer restore()
	if err != nil {
		return nil, err
	}
	count, err := builder.Count(ctx)
	if err != nil {
		r.log.Errorf("query problem tag count failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query problem tag count failed")
	}
	return &questionnaireV1.CountProblemTagResponse{Total: int64(count)}, nil
}

// List 分页查询标签列表。
func (r *ProblemTagRepo) List(ctx context.Context, req *paginationV1.PagingRequest) (*questionnaireV1.ListProblemTagResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 复用 fuzzyBuilder 的模糊谓词(分页用 builder.Clone,不重复叠加 where)
	builder, restore := r.buildFuzzyQueryOnly(req)
	defer restore()
	ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
	if err != nil {
		return nil, err
	}
	if ret == nil {
		return &questionnaireV1.ListProblemTagResponse{Total: 0, Items: nil}, nil
	}
	return &questionnaireV1.ListProblemTagResponse{Total: ret.Total, Items: ret.Items}, nil
}

// buildFuzzyQueryOnly 仅叠加名称/编码 ILIKE 谓词(供 List:分页/排序交泛型 ListWithPaging 处理,避免 where 重复)。
// 调用方须 defer 调用 restore 复原 req 的 query。
func (r *ProblemTagRepo) buildFuzzyQueryOnly(req *paginationV1.PagingRequest) (*ent.ProblemTagQuery, func()) {
	fuzzySelectors, restore := applyFuzzyQuery(req, problemTagFuzzyColumns)
	builder := r.entClient.Client().ProblemTag.Query()
	if len(fuzzySelectors) != 0 {
		builder.Modify(fuzzySelectors...)
	}
	return builder, restore
}

// IsExist 判断标签是否存在。
func (r *ProblemTagRepo) IsExist(ctx context.Context, id uint32) (bool, error) {
	exist, err := r.entClient.Client().ProblemTag.Query().
		Where(problemtag.IDEQ(id)).
		Exist(ctx)
	if err != nil {
		r.log.Errorf("query problem tag exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// IsCodeExist 判断租户内 code 是否已存在(租户隔离由 TenantPrivacy 注入)。
func (r *ProblemTagRepo) IsCodeExist(ctx context.Context, code string, excludeID uint32) (bool, error) {
	query := r.entClient.Client().ProblemTag.Query().Where(problemtag.CodeEQ(code))
	// 排除自身(更新场景)
	if excludeID != 0 {
		query = query.Where(problemtag.IDNEQ(excludeID))
	}
	exist, err := query.Exist(ctx)
	if err != nil {
		r.log.Errorf("query problem tag code exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// Get 查询标签详情。
func (r *ProblemTagRepo) Get(ctx context.Context, req *questionnaireV1.GetProblemTagRequest) (*questionnaireV1.ProblemTag, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().ProblemTag.Query()
	var whereCond []func(s *sql.Selector)
	switch req.QueryBy.(type) {
	default:
	case *questionnaireV1.GetProblemTagRequest_Id:
		whereCond = append(whereCond, problemtag.IDEQ(req.GetId()))
	}
	return r.repository.Get(ctx, builder, req.GetViewMask(), whereCond...)
}

// Create 创建标签。
func (r *ProblemTagRepo) Create(ctx context.Context, req *questionnaireV1.CreateProblemTagRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().ProblemTag.Create().
		SetName(req.Data.GetName()).
		SetCode(req.Data.GetCode()).
		SetNillableSortOrder(req.Data.SortOrder).
		SetNillableIsEnabled(req.Data.IsEnabled).
		SetNillableCreatedBy(req.Data.CreatedBy).
		SetCreatedAt(time.Now())
	if err := builder.Exec(ctx); err != nil {
		r.log.Errorf("insert problem tag failed: %s", err.Error())
		// code 唯一冲突(tenant,code)→ 409;其余 → 500(§4.3)
		return toConflictOr500(err, "tag code already exists", "insert problem tag failed")
	}
	return nil
}

// Update 更新标签(code immutable,不应出现在 update_mask)。
func (r *ProblemTagRepo) Update(ctx context.Context, req *questionnaireV1.UpdateProblemTagRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetId() == 0 {
		return adminV1.ErrorBadRequest("id is required")
	}
	if req.GetAllowMissing() {
		exist, err := r.IsExist(ctx, req.GetId())
		if err != nil {
			return err
		}
		if !exist {
			createReq := &questionnaireV1.CreateProblemTagRequest{Data: req.Data}
			createReq.Data.CreatedBy = createReq.Data.UpdatedBy
			createReq.Data.UpdatedBy = nil
			return r.Create(ctx, createReq)
		}
	}
	builder := r.entClient.Client().Debug().ProblemTag.Update()
	return r.repository.UpdateX(ctx, builder, req.Data, req.GetUpdateMask(),
		func(dto *questionnaireV1.ProblemTag) {
			builder.
				SetNillableName(dto.Name).
				SetNillableSortOrder(dto.SortOrder).
				SetNillableIsEnabled(dto.IsEnabled).
				SetNillableUpdatedBy(dto.UpdatedBy).
				SetUpdatedAt(time.Now())
		},
		func(s *sql.Selector) {
			s.Where(sql.EQ(problemtag.FieldID, req.GetId()))
		},
	)
}

// Delete 批量删除标签(关联清理在 service 层事务内做)。
func (r *ProblemTagRepo) Delete(ctx context.Context, req *questionnaireV1.DeleteProblemTagRequest) error {
	if req == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if len(req.GetIds()) == 0 {
		return nil
	}
	if _, err := r.entClient.Client().ProblemTag.Delete().
		Where(problemtag.IDIn(req.GetIds()...)).
		Exec(ctx); err != nil {
		r.log.Errorf("delete problem tags failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("delete problem tags failed")
	}
	return nil
}

// Client 暴露底层 ent 客户端(供 service 层开事务做级联清理)。
func (r *ProblemTagRepo) Client() *ent.Client {
	return r.entClient.Client()
}

// GetByIDs 按 ID 列表批量查询标签。
func (r *ProblemTagRepo) GetByIDs(ctx context.Context, ids []uint32) (map[uint32]*questionnaireV1.ProblemTag, error) {	if len(ids) == 0 {
		return nil, nil
	}
	entities, err := r.entClient.Client().ProblemTag.Query().
		Where(problemtag.IDIn(ids...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query problem tags by ids failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query data failed")
	}
	// 转 DTO 并按 ID 索引(供聚合避免 N+1)
	result := make(map[uint32]*questionnaireV1.ProblemTag, len(entities))
	for _, e := range entities {
		result[e.ID] = r.mapper.ToDTO(e)
	}
	return result, nil
}

// ProblemTagRelationRepo 问题-标签关联仓储(QUE-03)。
// 关联表无 enum、不暴露为独立 DTO,直接用 ent 客户端操作;tenant_id 由 TenantPrivacy 自动注入。
type ProblemTagRelationRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper
}

// NewProblemTagRelationRepo 构造关联仓储。
func NewProblemTagRelationRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *ProblemTagRelationRepo {
	return &ProblemTagRelationRepo{
		log:       ctx.NewLoggerHelper("que/problem-tag-relation/repo/admin-service"),
		entClient: entClient,
	}
}

// ReplaceTagsByProblemID 差量同步问题-标签关联(clean-then-bulk-insert,对齐 dict ReplaceByEntryID)。
// 须在调用方事务内执行(tx 由 service 通过 withTx 开启后传入)。
func (r *ProblemTagRelationRepo) ReplaceTagsByProblemID(ctx context.Context, tx *ent.Tx, problemID uint32, tagIDs []uint32) error {
	// 1. 清理旧关联(租户内,tenant_id 由 TenantPrivacy 注入)
	if _, err := tx.ProblemTagRelation.Delete().
		Where(problemtagrelation.ProblemIDEQ(problemID)).
		Exec(ctx); err != nil {
		r.log.Errorf("clear problem tag relations failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("clear problem tag relations failed")
	}
	// 2. 批量插入新关联(禁循环单条,用 CreateBulk)
	if len(tagIDs) == 0 {
		return nil
	}
	builders := make([]*ent.ProblemTagRelationCreate, 0, len(tagIDs))
	for _, tagID := range tagIDs {
		builders = append(builders, tx.ProblemTagRelation.Create().
			SetProblemID(problemID).
			SetTagID(tagID))
	}
	if err := tx.ProblemTagRelation.CreateBulk(builders...).Exec(ctx); err != nil {
		r.log.Errorf("bulk insert problem tag relations failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("bulk insert problem tag relations failed")
	}
	return nil
}

// ListTagIDsByProblemID 查询问题关联的标签 ID 列表(租户隔离)。
func (r *ProblemTagRelationRepo) ListTagIDsByProblemID(ctx context.Context, problemID uint32) ([]uint32, error) {
	relations, err := r.entClient.Client().ProblemTagRelation.Query().
		Where(problemtagrelation.ProblemIDEQ(problemID)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query tag ids by problem failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query data failed")
	}
	// 提取 tag ID 列表
	tagIDs := make([]uint32, 0, len(relations))
	for _, rel := range relations {
		tagIDs = append(tagIDs, rel.TagID)
	}
	return tagIDs, nil
}

// ListTagIDsByProblemIDs 批量查询多个问题的标签 ID 映射(一次 IN 查询,防 N+1,QUE-03 列表回填)。
func (r *ProblemTagRelationRepo) ListTagIDsByProblemIDs(ctx context.Context, problemIDs []uint32) (map[uint32][]uint32, error) {
	if len(problemIDs) == 0 {
		return nil, nil
	}
	// 一次 IN 查询所有关联(禁循环单条)
	relations, err := r.entClient.Client().ProblemTagRelation.Query().
		Where(problemtagrelation.ProblemIDIn(problemIDs...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query tag ids by problems failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query data failed")
	}
	// 分组 problemID→tagIDs
	out := make(map[uint32][]uint32, len(problemIDs))
	for _, rel := range relations {
		out[rel.ProblemID] = append(out[rel.ProblemID], rel.TagID)
	}
	return out, nil
}

// ListProblemIDsByTagID 按标签反查问题 ID 列表(QUE-03 反查,租户隔离)。
func (r *ProblemTagRelationRepo) ListProblemIDsByTagID(ctx context.Context, tagID uint32) ([]uint32, error) {
	relations, err := r.entClient.Client().ProblemTagRelation.Query().
		Where(problemtagrelation.TagIDEQ(tagID)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query problem ids by tag failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query data failed")
	}
	// 提取 problem ID 列表
	problemIDs := make([]uint32, 0, len(relations))
	for _, rel := range relations {
		problemIDs = append(problemIDs, rel.ProblemID)
	}
	return problemIDs, nil
}

// DeleteByProblemID 删除问题的全部关联(删问题时级联清理)。
func (r *ProblemTagRelationRepo) DeleteByProblemID(ctx context.Context, problemID uint32) error {
	if _, err := r.entClient.Client().ProblemTagRelation.Delete().
		Where(problemtagrelation.ProblemIDEQ(problemID)).
		Exec(ctx); err != nil {
		r.log.Errorf("delete relations by problem failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("delete relations failed")
	}
	return nil
}

// DeleteByTagID 删除标签的全部关联(删标签时级联清理)。
func (r *ProblemTagRelationRepo) DeleteByTagID(ctx context.Context, tagID uint32) error {
	if _, err := r.entClient.Client().ProblemTagRelation.Delete().
		Where(problemtagrelation.TagIDEQ(tagID)).
		Exec(ctx); err != nil {
		r.log.Errorf("delete relations by tag failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("delete relations failed")
	}
	return nil
}
