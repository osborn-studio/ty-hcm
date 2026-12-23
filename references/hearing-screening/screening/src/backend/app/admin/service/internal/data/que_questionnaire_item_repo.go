package data

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	entCrud "github.com/tx7do/go-crud/entgo"

	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	questionnaireV1 "go-wind-admin/api/gen/go/questionnaire/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/questionnaireitem"
)

// QuestionnaireItemRepo 问卷题目挂载仓储(QUE-08)。复用 SortOrder mixin 的 sort_order 列。
type QuestionnaireItemRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper     *mapper.CopierMapper[questionnaireV1.QuestionnaireItem, ent.QuestionnaireItem]
	repository *entCrud.Repository[
		ent.QuestionnaireItemQuery, ent.QuestionnaireItemSelect,
		ent.QuestionnaireItemCreate, ent.QuestionnaireItemCreateBulk,
		ent.QuestionnaireItemUpdate, ent.QuestionnaireItemUpdateOne,
		ent.QuestionnaireItemDelete,
		predicate.QuestionnaireItem,
		questionnaireV1.QuestionnaireItem, ent.QuestionnaireItem,
	]
}

// NewQuestionnaireItemRepo 构造题目挂载仓储。
func NewQuestionnaireItemRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *QuestionnaireItemRepo {
	repo := &QuestionnaireItemRepo{
		log:       ctx.NewLoggerHelper("que/questionnaire-item/repo/admin-service"),
		entClient: entClient,
		mapper:    mapper.NewCopierMapper[questionnaireV1.QuestionnaireItem, ent.QuestionnaireItem](),
	}
	repo.init()
	return repo
}

// init 注册泛型仓储与共享 Time converter(挂载无 enum 字段)。
func (r *QuestionnaireItemRepo) init() {
	r.repository = entCrud.NewRepository[
		ent.QuestionnaireItemQuery, ent.QuestionnaireItemSelect,
		ent.QuestionnaireItemCreate, ent.QuestionnaireItemCreateBulk,
		ent.QuestionnaireItemUpdate, ent.QuestionnaireItemUpdateOne,
		ent.QuestionnaireItemDelete,
		predicate.QuestionnaireItem,
		questionnaireV1.QuestionnaireItem, ent.QuestionnaireItem,
	](r.mapper)
	// 共享 Time converter
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
}

// IsExist 判断挂载是否存在。
func (r *QuestionnaireItemRepo) IsExist(ctx context.Context, id uint32) (bool, error) {
	exist, err := r.entClient.Client().QuestionnaireItem.Query().
		Where(questionnaireitem.IDEQ(id)).
		Exist(ctx)
	if err != nil {
		r.log.Errorf("query questionnaire item exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// GetQuestionnaireIDInTx 事务内取挂载条目的所属问卷ID（归属校验用，P1-3；未命中 NotFound）。
func (r *QuestionnaireItemRepo) GetQuestionnaireIDInTx(ctx context.Context, tx *ent.Tx, itemID uint32) (uint32, error) {
	row, err := tx.QuestionnaireItem.Query().
		Where(questionnaireitem.IDEQ(itemID)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return 0, adminV1.ErrorNotFound("questionnaire item not found")
		}
		r.log.Errorf("query questionnaire item owner failed: %s", err.Error())
		return 0, adminV1.ErrorInternalServerError("query questionnaire item failed")
	}
	return row.QuestionnaireID, nil
}

// ListByQuestionnaireID 按问卷取有序挂载列表(sort_order 升序)。
func (r *QuestionnaireItemRepo) ListByQuestionnaireID(ctx context.Context, questionnaireID uint32) ([]*questionnaireV1.QuestionnaireItem, error) {
	entities, err := r.entClient.Client().QuestionnaireItem.Query().
		Where(questionnaireitem.QuestionnaireIDEQ(questionnaireID)).
		Order(ent.Asc(questionnaireitem.FieldSortOrder)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query questionnaire items failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query data failed")
	}
	// 批量转 DTO
	dtos := make([]*questionnaireV1.QuestionnaireItem, 0, len(entities))
	for _, e := range entities {
		dtos = append(dtos, r.mapper.ToDTO(e))
	}
	return dtos, nil
}

// ListByQuestionnaireIDs 批量按问卷取挂载列表(sort_order 升序;DAT 行数据题干解析,计划 555193 附加读方法)。
func (r *QuestionnaireItemRepo) ListByQuestionnaireIDs(ctx context.Context, questionnaireIDs []uint32) ([]*questionnaireV1.QuestionnaireItem, error) {
	// 空入参防全表
	if len(questionnaireIDs) == 0 {
		return nil, nil
	}
	entities, err := r.entClient.Client().QuestionnaireItem.Query().
		Where(questionnaireitem.QuestionnaireIDIn(questionnaireIDs...)).
		Order(ent.Asc(questionnaireitem.FieldSortOrder)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query questionnaire items by ids failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query data failed")
	}
	// 批量转 DTO
	dtos := make([]*questionnaireV1.QuestionnaireItem, 0, len(entities))
	for _, e := range entities {
		dtos = append(dtos, r.mapper.ToDTO(e))
	}
	return dtos, nil
}

// applyItemCreateFields 公共挂载创建字段映射(DRY:newCreate 与 CreateInTx 复用)。
func applyItemCreateFields(b *ent.QuestionnaireItemCreate, data *questionnaireV1.QuestionnaireItem) {
	b.SetQuestionnaireID(data.GetQuestionnaireId()).
		SetProblemID(data.GetProblemId()).
		SetNillableRequired(data.Required).
		SetNillableOverrideTitle(data.OverrideTitle).
		SetNillableOverrideConfig(nillableJSON(data.OverrideConfig)).
		SetNillableSortOrder(data.SortOrder).
		SetNillableCreatedBy(data.CreatedBy).
		SetCreatedAt(time.Now())
}

// newCreate 组装挂载创建构造器(客户端连接)。
func (r *QuestionnaireItemRepo) newCreate(data *questionnaireV1.QuestionnaireItem) *ent.QuestionnaireItemCreate {
	b := r.entClient.Client().QuestionnaireItem.Create()
	applyItemCreateFields(b, data)
	return b
}

// CreateInTx 在指定事务内新增单个挂载(供 CreateItem 子资源复用 questionnaire 锁同一 tx)。
func (r *QuestionnaireItemRepo) CreateInTx(ctx context.Context, tx *ent.Tx, data *questionnaireV1.QuestionnaireItem) error {
	if data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	b := tx.QuestionnaireItem.Create()
	applyItemCreateFields(b, data)
	if err := b.Exec(ctx); err != nil {
		r.log.Errorf("insert questionnaire item(tx) failed: %s", err.Error())
		// 唯一挂载冲突(questionnaire_id,problem_id)→ 409;其余 → 500(§4.8)
		return toConflictOr500(err, "problem already mounted in this questionnaire", "insert questionnaire item failed")
	}
	return nil
}

// ExistsByQuestionnaireProblem 判断(问卷,问题)挂载是否已存在(唯一约束前置校验)。
func (r *QuestionnaireItemRepo) ExistsByQuestionnaireProblem(ctx context.Context, questionnaireID, problemID uint32) (bool, error) {
	exist, err := r.entClient.Client().QuestionnaireItem.Query().
		Where(
			questionnaireitem.QuestionnaireIDEQ(questionnaireID),
			questionnaireitem.ProblemIDEQ(problemID),
		).
		Exist(ctx)
	if err != nil {
		r.log.Errorf("query item exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// UpdateWithTx 在指定事务内更新挂载(override/required/sort_order;struct_version bump 在 questionnaire 侧)。
func (r *QuestionnaireItemRepo) UpdateWithTx(ctx context.Context, tx *ent.Tx, req *questionnaireV1.UpdateQuestionnaireItemRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetId() == 0 {
		return adminV1.ErrorBadRequest("id is required")
	}
	builder := tx.QuestionnaireItem.Update()
	return r.repository.UpdateX(ctx, builder, req.Data, req.GetUpdateMask(),
		func(dto *questionnaireV1.QuestionnaireItem) {
			builder.
				SetNillableRequired(dto.Required).
				SetNillableOverrideTitle(dto.OverrideTitle).
				SetNillableOverrideConfig(nillableJSON(dto.OverrideConfig)).
				SetNillableSortOrder(dto.SortOrder).
				SetNillableUpdatedBy(dto.UpdatedBy).
				SetUpdatedAt(time.Now())
		},
		func(s *sql.Selector) {
			s.Where(sql.EQ(questionnaireitem.FieldID, req.GetId()))
		},
	)
}

// DeleteByIDInTx 在指定事务内删除单个挂载(供 DeleteItem 复用 questionnaire 锁同一 tx)。
func (r *QuestionnaireItemRepo) DeleteByIDInTx(ctx context.Context, tx *ent.Tx, id uint32) error {
	if _, err := tx.QuestionnaireItem.Delete().
		Where(questionnaireitem.IDEQ(id)).
		Exec(ctx); err != nil {
		r.log.Errorf("delete questionnaire item(tx) failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("delete questionnaire item failed")
	}
	return nil
}

// Create 新增单个题目挂载。
func (r *QuestionnaireItemRepo) Create(ctx context.Context, data *questionnaireV1.QuestionnaireItem) error {
	if data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if err := r.newCreate(data).Exec(ctx); err != nil {
		r.log.Errorf("insert questionnaire item failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("insert questionnaire item failed")
	}
	return nil
}

// BatchCreate 批量新增题目挂载(同问卷)。
func (r *QuestionnaireItemRepo) BatchCreate(ctx context.Context, list []*questionnaireV1.QuestionnaireItem) error {
	if len(list) == 0 {
		return nil
	}
	bulk := make([]*ent.QuestionnaireItemCreate, 0, len(list))
	for _, dto := range list {
		bulk = append(bulk, r.newCreate(dto))
	}
	if err := r.entClient.Client().QuestionnaireItem.CreateBulk(bulk...).Exec(ctx); err != nil {
		r.log.Errorf("batch insert questionnaire items failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("batch insert questionnaire items failed")
	}
	return nil
}

// Update 更新题目挂载(override/required/sort_order,struct_version+1 在 service 层)。
func (r *QuestionnaireItemRepo) Update(ctx context.Context, req *questionnaireV1.UpdateQuestionnaireItemRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetId() == 0 {
		return adminV1.ErrorBadRequest("id is required")
	}
	builder := r.entClient.Client().Debug().QuestionnaireItem.Update()
	return r.repository.UpdateX(ctx, builder, req.Data, req.GetUpdateMask(),
		func(dto *questionnaireV1.QuestionnaireItem) {
			builder.
				SetNillableRequired(dto.Required).
				SetNillableOverrideTitle(dto.OverrideTitle).
				SetNillableOverrideConfig(nillableJSON(dto.OverrideConfig)).
				SetNillableSortOrder(dto.SortOrder).
				SetNillableUpdatedBy(dto.UpdatedBy).
				SetUpdatedAt(time.Now())
		},
		func(s *sql.Selector) {
			s.Where(sql.EQ(questionnaireitem.FieldID, req.GetId()))
		},
	)
}

// DeleteByID 删除单个挂载。
func (r *QuestionnaireItemRepo) DeleteByID(ctx context.Context, id uint32) error {
	if _, err := r.entClient.Client().QuestionnaireItem.Delete().
		Where(questionnaireitem.IDEQ(id)).
		Exec(ctx); err != nil {
		r.log.Errorf("delete questionnaire item failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("delete questionnaire item failed")
	}
	return nil
}

// ReplaceItemsByQuestionnaireID 差量同步问卷题目挂载(clean-then-bulk-insert)。
// 供 clone/publish/结构编辑复用同一事务;须在调用方事务内执行(tx 由 service 传入)。
func (r *QuestionnaireItemRepo) ReplaceItemsByQuestionnaireID(ctx context.Context, tx *ent.Tx, questionnaireID uint32, items []*questionnaireV1.QuestionnaireItem) error {
	// 1. 清理旧挂载(租户内)
	if _, err := tx.QuestionnaireItem.Delete().
		Where(questionnaireitem.QuestionnaireIDEQ(questionnaireID)).
		Exec(ctx); err != nil {
		r.log.Errorf("clear questionnaire items failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("clear questionnaire items failed")
	}
	// 2. 批量插入新挂载(空列表仅清理)
	if len(items) == 0 {
		return nil
	}
	builders := make([]*ent.QuestionnaireItemCreate, 0, len(items))
	for _, item := range items {
		builders = append(builders, tx.QuestionnaireItem.Create().
			SetQuestionnaireID(questionnaireID).
			SetProblemID(item.GetProblemId()).
			SetNillableRequired(item.Required).
			SetNillableOverrideTitle(item.OverrideTitle).
			SetNillableOverrideConfig(nillableJSON(item.OverrideConfig)).
			SetNillableSortOrder(item.SortOrder))
	}
	if err := tx.QuestionnaireItem.CreateBulk(builders...).Exec(ctx); err != nil {
		r.log.Errorf("bulk insert questionnaire items failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("bulk insert questionnaire items failed")
	}
	return nil
}

// ToDTO 将 ent 实体转为 DTO(供 clone 深拷贝 items 时转换)。
func (r *QuestionnaireItemRepo) ToDTO(e *ent.QuestionnaireItem) *questionnaireV1.QuestionnaireItem {
	return r.mapper.ToDTO(e)
}

// CountByQuestionnaireID 统计问卷挂载题数(发布前置校验:>=1 enabled 题)。
func (r *QuestionnaireItemRepo) CountByQuestionnaireID(ctx context.Context, questionnaireID uint32) (int, error) {
	count, err := r.entClient.Client().QuestionnaireItem.Query().
		Where(questionnaireitem.QuestionnaireIDEQ(questionnaireID)).
		Count(ctx)
	if err != nil {
		r.log.Errorf("count questionnaire items failed: %s", err.Error())
		return 0, adminV1.ErrorInternalServerError("count failed")
	}
	return count, nil
}

// ExistsByProblemID 判断问题是否被任一问卷挂载,返回是否被引用及引用它的问卷 ID 列表(去重)。
// 供 Problem 引用态守卫(AC-10):被引用时 title/options/question_type 不可改。
func (r *QuestionnaireItemRepo) ExistsByProblemID(ctx context.Context, problemID uint32) (bool, []uint32, error) {
	items, err := r.entClient.Client().QuestionnaireItem.Query().
		Where(questionnaireitem.ProblemIDEQ(problemID)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query references by problem failed: %s", err.Error())
		return false, nil, adminV1.ErrorInternalServerError("query references failed")
	}
	if len(items) == 0 {
		return false, nil, nil
	}
	// 收集去重的问卷 ID
	seen := make(map[uint32]struct{}, len(items))
	qids := make([]uint32, 0, len(items))
	for _, it := range items {
		if _, ok := seen[it.QuestionnaireID]; !ok {
			seen[it.QuestionnaireID] = struct{}{}
			qids = append(qids, it.QuestionnaireID)
		}
	}
	return true, qids, nil
}

// FindReferencedMap 批量查询问题→问卷ID列表映射(一次 IN 查询,禁循环单条)。
// 供批量删除引用态守卫(AC-15):返回被引用的 problem→[questionnaireIds]。
func (r *QuestionnaireItemRepo) FindReferencedMap(ctx context.Context, problemIDs []uint32) (map[uint32][]uint32, error) {
	if len(problemIDs) == 0 {
		return nil, nil
	}
	items, err := r.entClient.Client().QuestionnaireItem.Query().
		Where(questionnaireitem.ProblemIDIn(problemIDs...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query referenced map failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query references failed")
	}
	// 分组 problemID→questionnaireIDs(组内去重)
	result := make(map[uint32][]uint32)
	dedup := make(map[uint32]map[uint32]struct{})
	for _, it := range items {
		if _, ok := dedup[it.ProblemID]; !ok {
			dedup[it.ProblemID] = make(map[uint32]struct{})
		}
		if _, ok := dedup[it.ProblemID][it.QuestionnaireID]; !ok {
			dedup[it.ProblemID][it.QuestionnaireID] = struct{}{}
			result[it.ProblemID] = append(result[it.ProblemID], it.QuestionnaireID)
		}
	}
	return result, nil
}
