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
	"github.com/tx7do/go-utils/trans"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	questionnaireV1 "go-wind-admin/api/gen/go/questionnaire/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/actactivity"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/questionnaire"
	"go-wind-admin/app/admin/service/internal/data/ent/subjectanswer"
)

// QuestionnaireRepo 问卷仓储(QUE-04~QUE-12)。
// ⚠️ 严禁叠加 SwitchStatus(自定义 status enum);乐观锁/结构版本由 service 手写自增。
type QuestionnaireRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper          *mapper.CopierMapper[questionnaireV1.Questionnaire, ent.Questionnaire]
	statusConverter *mapper.EnumTypeConverter[questionnaireV1.QuestionnaireStatus, questionnaire.Status]
	sourceConverter *mapper.EnumTypeConverter[questionnaireV1.SourceType, questionnaire.SourceType]

	repository *entCrud.Repository[
		ent.QuestionnaireQuery, ent.QuestionnaireSelect,
		ent.QuestionnaireCreate, ent.QuestionnaireCreateBulk,
		ent.QuestionnaireUpdate, ent.QuestionnaireUpdateOne,
		ent.QuestionnaireDelete,
		predicate.Questionnaire,
		questionnaireV1.Questionnaire, ent.Questionnaire,
	]
}

// NewQuestionnaireRepo 构造问卷仓储。
func NewQuestionnaireRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *QuestionnaireRepo {
	repo := &QuestionnaireRepo{
		log:       ctx.NewLoggerHelper("que/questionnaire/repo/admin-service"),
		entClient: entClient,
		mapper:    mapper.NewCopierMapper[questionnaireV1.Questionnaire, ent.Questionnaire](),
		// 生命周期态枚举转换器(status 字段)
		statusConverter: mapper.NewEnumTypeConverter[questionnaireV1.QuestionnaireStatus, questionnaire.Status](
			questionnaireV1.QuestionnaireStatus_name,
			questionnaireV1.QuestionnaireStatus_value,
		),
		// 溯源类型枚举转换器(source_type 字段)
		sourceConverter: mapper.NewEnumTypeConverter[questionnaireV1.SourceType, questionnaire.SourceType](
			questionnaireV1.SourceType_name,
			questionnaireV1.SourceType_value,
		),
	}
	repo.init()
	return repo
}

// init 注册泛型仓储与共享 Time + status/source_type enum converter。
func (r *QuestionnaireRepo) init() {
	r.repository = entCrud.NewRepository[
		ent.QuestionnaireQuery, ent.QuestionnaireSelect,
		ent.QuestionnaireCreate, ent.QuestionnaireCreateBulk,
		ent.QuestionnaireUpdate, ent.QuestionnaireUpdateOne,
		ent.QuestionnaireDelete,
		predicate.Questionnaire,
		questionnaireV1.Questionnaire, ent.Questionnaire,
	](r.mapper)
	// 共享 Time converter
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	// status / source_type 枚举 converter(用共享助手 enumConverterPairs 覆盖值型↔指针全组合,
	// 修复 RR-MAP-01:旧 NewConverterPair 仅注册指针↔指针,经 List/Get 枚举值丢失返回 null)
	r.mapper.AppendConverters(enumConverterPairs(r.statusConverter))
	r.mapper.AppendConverters(enumConverterPairs(r.sourceConverter))
}

// questionnaireFuzzyColumns 问卷名称做全模糊匹配的字段映射(name 同名列)。
var questionnaireFuzzyColumns = []fuzzyColumn{
	{jsonKey: "name", column: questionnaire.FieldName},
}

// fuzzyBuilder 名称全模糊预处理后,返回叠加了 ILIKE 谓词与泛型 where 谓词的查询构造器。
// 调用方须 defer 调用 restore 复原 req 的 query(保持请求不可变)。err 非空时 builder 不可用。
// 抽取自 Count/List 公共前置逻辑(满足方法行数红线)。
func (r *QuestionnaireRepo) fuzzyBuilder(req *paginationV1.PagingRequest) (builder *ent.QuestionnaireQuery, restore func(), err error) {
	// 全模糊预处理:改写 query 裸键 + 收集 ILIKE 谓词(命中字段已从泛型 EQ 剔除)
	fuzzySelectors, restore := applyFuzzyQuery(req, questionnaireFuzzyColumns)
	builder = r.entClient.Client().Questionnaire.Query()
	// 叠加模糊谓词到 builder
	if len(fuzzySelectors) != 0 {
		builder.Modify(fuzzySelectors...)
	}
	whereSelectors, _, qErr := r.repository.BuildListSelectorWithPaging(builder, req)
	// 非法 query/filter 解析错误须显式拒绝(对齐 dict_entry_repo 范式,禁吞→错误计数)
	if qErr != nil {
		err = adminV1.ErrorBadRequest("invalid query parameter")
		return builder, restore, err
	}
	if len(whereSelectors) != 0 {
		builder.Modify(whereSelectors...)
	}
	return builder, restore, nil
}

// Count 统计问卷数量。
func (r *QuestionnaireRepo) Count(ctx context.Context, req *paginationV1.PagingRequest) (*questionnaireV1.CountQuestionnaireResponse, error) {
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
		r.log.Errorf("query questionnaire count failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query questionnaire count failed")
	}
	return &questionnaireV1.CountQuestionnaireResponse{Total: int64(count)}, nil
}

// List 分页查询问卷列表。
func (r *QuestionnaireRepo) List(ctx context.Context, req *paginationV1.PagingRequest) (*questionnaireV1.ListQuestionnaireResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 复用模糊谓词(分页/排序交泛型 ListWithPaging 处理,避免 where 重复)
	builder, restore := r.buildFuzzyQueryOnly(req)
	defer restore()
	ret, err := r.repository.ListWithPaging(ctx, builder, builder.Clone(), req)
	if err != nil {
		return nil, err
	}
	if ret == nil {
		return &questionnaireV1.ListQuestionnaireResponse{Total: 0, Items: nil}, nil
	}
	return &questionnaireV1.ListQuestionnaireResponse{Total: ret.Total, Items: ret.Items}, nil
}

// buildFuzzyQueryOnly 仅叠加名称 ILIKE 谓词(供 List:分页/排序交泛型 ListWithPaging 处理,避免 where 重复)。
// 调用方须 defer 调用 restore 复原 req 的 query。
func (r *QuestionnaireRepo) buildFuzzyQueryOnly(req *paginationV1.PagingRequest) (*ent.QuestionnaireQuery, func()) {
	fuzzySelectors, restore := applyFuzzyQuery(req, questionnaireFuzzyColumns)
	builder := r.entClient.Client().Questionnaire.Query()
	if len(fuzzySelectors) != 0 {
		builder.Modify(fuzzySelectors...)
	}
	return builder, restore
}

// IsExist 判断问卷是否存在。
func (r *QuestionnaireRepo) IsExist(ctx context.Context, id uint32) (bool, error) {
	exist, err := r.entClient.Client().Questionnaire.Query().
		Where(questionnaire.IDEQ(id)).
		Exist(ctx)
	if err != nil {
		r.log.Errorf("query questionnaire exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// GetOne 按 ID 取问卷实体(service 层组装 detail+items)。
func (r *QuestionnaireRepo) GetOne(ctx context.Context, id uint32) (*ent.Questionnaire, error) {
	entity, err := r.entClient.Client().Questionnaire.Query().
		Where(questionnaire.IDEQ(id)).
		Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("questionnaire not found")
		}
		r.log.Errorf("query questionnaire failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query data failed")
	}
	return entity, nil
}

// Get 查询问卷详情 DTO(支持 view_mask 列投影)。
func (r *QuestionnaireRepo) Get(ctx context.Context, req *questionnaireV1.GetQuestionnaireRequest) (*questionnaireV1.Questionnaire, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().Questionnaire.Query()
	var whereCond []func(s *sql.Selector)
	switch req.QueryBy.(type) {
	default:
	case *questionnaireV1.GetQuestionnaireRequest_Id:
		whereCond = append(whereCond, questionnaire.IDEQ(req.GetId()))
	}
	return r.repository.Get(ctx, builder, req.GetViewMask(), whereCond...)
}

// newCreate 组装问卷创建构造器(DTO → ent create)。
func (r *QuestionnaireRepo) newCreate(data *questionnaireV1.Questionnaire) *ent.QuestionnaireCreate {
	builder := r.entClient.Client().Questionnaire.Create().
		SetName(data.GetName()).
		SetNillableDescription(data.Description).
		SetNillableIsTemplate(data.IsTemplate).
		SetNillableStatus(r.statusConverter.ToEntity(data.Status)).
		SetNillableStructVersion(data.StructVersion).
		SetNillableLockVersion(data.LockVersion).
		SetNillableSourceType(r.sourceConverter.ToEntity(data.SourceType)).
		SetNillableSourceID(data.SourceId).
		SetNillableScoringRules(nillableJSON(data.ScoringRules)).
		SetNillableIsEnabled(data.IsEnabled).
		SetNillableCreatedBy(data.CreatedBy).
		SetCreatedAt(time.Now())
	// 显式指定 ID(导入场景);published_at/published_by/locked_at 新建时留空,由发布流程写
	if data.Id != nil {
		builder.SetID(data.GetId())
	}
	return builder
}

// Create 创建问卷(QUE-04)。
func (r *QuestionnaireRepo) Create(ctx context.Context, req *questionnaireV1.CreateQuestionnaireRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if err := r.newCreate(req.Data).Exec(ctx); err != nil {
		r.log.Errorf("insert questionnaire failed: %s", err.Error())
		// 唯一索引冲突(tenant,name,is_template)→ 409;其余 → 500(AC-08 DB 兜底)
		return toConflictOr500(err, "questionnaire name already exists in tenant", "insert questionnaire failed")
	}
	return nil
}

// CreateWithTx 在指定事务内创建问卷(供 clone/publish 复用同一 tx),返回新建实体。
func (r *QuestionnaireRepo) CreateWithTx(ctx context.Context, tx *ent.Tx, data *questionnaireV1.Questionnaire) (*ent.Questionnaire, error) {
	if data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := tx.Questionnaire.Create().
		SetName(data.GetName()).
		SetNillableDescription(data.Description).
		SetNillableIsTemplate(data.IsTemplate).
		SetNillableStatus(r.statusConverter.ToEntity(data.Status)).
		SetNillableStructVersion(data.StructVersion).
		SetNillableLockVersion(trans.Ptr(uint32(0))).
		SetNillableSourceType(r.sourceConverter.ToEntity(data.SourceType)).
		SetNillableSourceID(data.SourceId).
		SetNillableScoringRules(nillableJSON(data.ScoringRules)).
		SetNillableIsEnabled(data.IsEnabled).
		SetNillableCreatedBy(data.CreatedBy).
		SetCreatedAt(time.Now())
	// 克隆副本强制重置发布/锁定留痕(published_at/by、locked_at 留空)
	entity, err := builder.Save(ctx)
	if err != nil {
		r.log.Errorf("create questionnaire with tx failed: %s", err.Error())
		// 克隆/发布路径名称冲突 → 409;其余 → 500(AC-08 / §4.5-4.7)
		return nil, toConflictOr500(err, "questionnaire name already exists in tenant", "create questionnaire failed")
	}
	return entity, nil
}

// applyUpdateSetter 公共业务字段映射(DRY:Update 与 UpdateWithTx 复用;不含 lock_version/struct_version,二者由乐观锁/结构 bump 逻辑管理)。
func (r *QuestionnaireRepo) applyUpdateSetter(builder *ent.QuestionnaireUpdate, dto *questionnaireV1.Questionnaire) {
	builder.
		SetNillableName(dto.Name).
		SetNillableDescription(dto.Description).
		SetNillableIsTemplate(dto.IsTemplate).
		SetNillableStatus(r.statusConverter.ToEntity(dto.Status)).
		SetNillableSourceType(r.sourceConverter.ToEntity(dto.SourceType)).
		SetNillableSourceID(dto.SourceId).
		SetNillableScoringRules(nillableJSON(dto.ScoringRules)).
		SetNillableIsEnabled(dto.IsEnabled).
		SetNillableUpdatedBy(dto.UpdatedBy).
		SetUpdatedAt(time.Now())
}

// Update 更新问卷(泛型 UpdateX 支持 update_mask + allow_missing;不含版本 bump,乐观锁路径用 UpdateWithTx)。
func (r *QuestionnaireRepo) Update(ctx context.Context, req *questionnaireV1.UpdateQuestionnaireRequest) error {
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
			createReq := &questionnaireV1.CreateQuestionnaireRequest{Data: req.Data}
			createReq.Data.CreatedBy = createReq.Data.UpdatedBy
			createReq.Data.UpdatedBy = nil
			return r.Create(ctx, createReq)
		}
	}
	builder := r.entClient.Client().Debug().Questionnaire.Update()
	// 复用泛型更新(字段掩码 + 公共业务 setter)
	return r.repository.UpdateX(ctx, builder, req.Data, req.GetUpdateMask(),
		func(dto *questionnaireV1.Questionnaire) { r.applyUpdateSetter(builder, dto) },
		func(s *sql.Selector) {
			s.Where(sql.EQ(questionnaire.FieldID, req.GetId()))
		},
	)
}

// Client 暴露底层 ent 客户端(供 service 层开事务做乐观锁/锁定守卫)。
func (r *QuestionnaireRepo) Client() *ent.Client {
	return r.entClient.Client()
}

// ToDTO 将 ent 实体转为 DTO(供 clone/publish 等需直接操作实体的场景)。
func (r *QuestionnaireRepo) ToDTO(e *ent.Questionnaire) *questionnaireV1.Questionnaire {
	return r.mapper.ToDTO(e)
}

// UpdateWithTx 在指定事务内更新问卷,自增 lock_version(乐观锁),按需自增 struct_version(结构变更)。
// current 为 FOR UPDATE 读到的当前实体(提供当前版本号);bumpStruct 控制是否 bump 结构版本。
func (r *QuestionnaireRepo) UpdateWithTx(ctx context.Context, tx *ent.Tx, req *questionnaireV1.UpdateQuestionnaireRequest, current *ent.Questionnaire, bumpStruct bool) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetId() == 0 {
		return adminV1.ErrorBadRequest("id is required")
	}
	builder := tx.Questionnaire.Update()
	// 复用泛型更新(事务内 + 公共业务 setter + 版本 bump)
	return r.repository.UpdateX(ctx, builder, req.Data, req.GetUpdateMask(),
		func(dto *questionnaireV1.Questionnaire) {
			r.applyUpdateSetter(builder, dto)
			// 乐观锁版本自增(每次 UPDATE +1)
			builder.SetLockVersion(current.LockVersion + 1)
			// 结构变更自增 struct_version(DAT 答卷快照锚点)
			if bumpStruct {
				builder.SetStructVersion(current.StructVersion + 1)
			}
		},
		func(s *sql.Selector) {
			s.Where(sql.EQ(questionnaire.FieldID, req.GetId()))
		},
	)
}

// IncrementStructVersionInTx 在事务内对指定问卷自增 struct_version(供 item 子资源变更复用同一 tx)。
func (r *QuestionnaireRepo) IncrementStructVersionInTx(ctx context.Context, tx *ent.Tx, questionnaireID uint32, fromVersion uint32) error {
	if _, err := tx.Questionnaire.Update().
		Where(questionnaire.IDEQ(questionnaireID)).
		SetStructVersion(fromVersion + 1).
		Save(ctx); err != nil {
		r.log.Errorf("increment struct version failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("increment struct version failed")
	}
	return nil
}

// BatchDeleteWithTx 在事务内批量删除问卷(供 Delete 级联清理后原子提交)。
func (r *QuestionnaireRepo) BatchDeleteWithTx(ctx context.Context, tx *ent.Tx, ids []uint32) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := tx.Questionnaire.Delete().
		Where(questionnaire.IDIn(ids...)).
		Exec(ctx); err != nil {
		r.log.Errorf("batch delete questionnaires(tx) failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("batch delete questionnaires failed")
	}
	return nil
}

// PublishInTx 在事务内将问卷置为 PUBLISHED 并写发布留痕(published_at=now,published_by=operator)。
func (r *QuestionnaireRepo) PublishInTx(ctx context.Context, tx *ent.Tx, id, operatorID uint32) error {
	if _, err := tx.Questionnaire.Update().
		Where(questionnaire.IDEQ(id)).
		SetStatus(questionnaire.StatusPublished).
		SetPublishedAt(time.Now()).
		SetPublishedBy(operatorID).
		Save(ctx); err != nil {
		r.log.Errorf("publish questionnaire failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("publish questionnaire failed")
	}
	return nil
}

// UnpublishInTx 在事务内将问卷撤回为 DRAFT(保留 published_at/published_by 作历史留痕)。
func (r *QuestionnaireRepo) UnpublishInTx(ctx context.Context, tx *ent.Tx, id uint32) error {
	if _, err := tx.Questionnaire.Update().
		Where(questionnaire.IDEQ(id)).
		SetStatus(questionnaire.StatusDraft).
		Save(ctx); err != nil {
		r.log.Errorf("unpublish questionnaire failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("unpublish questionnaire failed")
	}
	return nil
}

// MarkPublishedInTx 跨模块 hook(ACT):仅当 status=DRAFT 且 is_template=false 时写发布留痕+PUBLISHED。
// 返回是否实际发生流转(供幂等判定)。已 PUBLISHED/LOCKED 不改。
func (r *QuestionnaireRepo) MarkPublishedInTx(ctx context.Context, tx *ent.Tx, id, operatorID uint32) (bool, error) {
	n, err := tx.Questionnaire.Update().
		Where(
			questionnaire.IDEQ(id),
			questionnaire.StatusEQ(questionnaire.StatusDraft),
			questionnaire.IsTemplateEQ(false),
		).
		SetStatus(questionnaire.StatusPublished).
		SetPublishedAt(time.Now()).
		SetPublishedBy(operatorID).
		Save(ctx)
	if err != nil {
		r.log.Errorf("mark published failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("mark published failed")
	}
	// 影响行数>0 表示发生了 DRAFT→PUBLISHED 流转
	return n > 0, nil
}

// MarkUsedInTx 跨模块 hook(DAT 首条答卷):UPDATE status=LOCKED,locked_at WHERE status<>LOCKED AND is_template=false。
// 返回影响行数(0 视为幂等成功:并发首答行锁串行化,后到者已 LOCKED)。事务由调用方开。
func (r *QuestionnaireRepo) MarkUsedInTx(ctx context.Context, tx *ent.Tx, id uint32) (int, error) {
	n, err := tx.Questionnaire.Update().
		Where(
			questionnaire.IDEQ(id),
			questionnaire.StatusNEQ(questionnaire.StatusLocked),
			questionnaire.IsTemplateEQ(false),
		).
		SetStatus(questionnaire.StatusLocked).
		SetLockedAt(time.Now()).
		Save(ctx)
	if err != nil {
		r.log.Errorf("mark used failed: %s", err.Error())
		return 0, adminV1.ErrorInternalServerError("mark used failed")
	}
	return n, nil
}

// ExistsUsed 跨表 EXISTS：问卷被存活活动引用且该活动名下已产生答卷（D-06 AND，PRD §4.9）。
// 租户由 Query 侧 TenantPrivacy 自动注入（读侧隔离生效，方法签名不带 tenantID）。
func (r *QuestionnaireRepo) ExistsUsed(ctx context.Context, questionnaireID uint32) (bool, error) {
	// ① 引用该问卷的存活活动 ID 集
	actIDs, err := r.entClient.Client().ActActivity.Query().
		Where(actactivity.QuestionnaireIDEQ(questionnaireID), actactivity.DeletedTokenEQ(0)).
		IDs(ctx)
	if err != nil {
		return false, r.wrapUsageErr(err, "查询引用活动失败")
	}
	// 未被任何活动引用 → 未使用
	if len(actIDs) == 0 {
		return false, nil
	}
	// ② 这些活动名下是否已产生答卷（answer.activity_id ∈ 引用活动集）
	exists, err := r.entClient.Client().SubjectAnswer.Query().
		Where(subjectanswer.ActivityIDIn(actIDs...)).
		Exist(ctx)
	if err != nil {
		return false, r.wrapUsageErr(err, "查询答卷存在性失败")
	}
	return exists, nil
}

// AggregateUsage 跨表聚合问卷使用情况（引用场次数/答卷总数/各场次答卷明细，PRD §4.10；单次 GroupBy 禁 N+1）。
// last_answered_at 暂不回填（optional，规避时间聚合跨驱动扫描风险）。
func (r *QuestionnaireRepo) AggregateUsage(ctx context.Context, questionnaireID uint32) (*questionnaireV1.QuestionnaireUsageResponse, error) {
	// ① 引用该问卷的存活活动（id + name）
	acts, err := r.entClient.Client().ActActivity.Query().
		Where(actactivity.QuestionnaireIDEQ(questionnaireID), actactivity.DeletedTokenEQ(0)).
		All(ctx)
	if err != nil {
		return nil, r.wrapUsageErr(err, "查询引用活动失败")
	}
	resp := &questionnaireV1.QuestionnaireUsageResponse{
		IsUsed:                  trans.Ptr(false),
		ReferencedActivityCount: trans.Ptr(uint32(len(acts))),
		AnswerCount:             trans.Ptr(uint64(0)),
	}
	// 未被引用 → 空使用情况
	if len(acts) == 0 {
		return resp, nil
	}
	// 活动 ID 集 + 名称索引
	actIDs := make([]uint32, 0, len(acts))
	nameByID := make(map[uint32]string, len(acts))
	for _, a := range acts {
		actIDs = append(actIDs, a.ID)
		if a.Name != nil {
			nameByID[a.ID] = *a.Name
		}
	}
	// ② 按活动分组统计答卷数（一次 GroupBy，禁 N+1）
	var grp []struct {
		ActivityID uint32 `json:"activity_id"`
		Count      int    `json:"count"`
	}
	if err = r.entClient.Client().SubjectAnswer.Query().
		Where(subjectanswer.ActivityIDIn(actIDs...)).
		GroupBy(subjectanswer.FieldActivityID).
		Aggregate(ent.Count()).
		Scan(ctx, &grp); err != nil {
		return nil, r.wrapUsageErr(err, "聚合答卷数失败")
	}
	// ③ 组装场次明细 + 合计
	var total uint64
	sessions := make([]*questionnaireV1.QuestionnaireUsageSession, 0, len(grp))
	for _, g := range grp {
		total += uint64(g.Count)
		sessions = append(sessions, &questionnaireV1.QuestionnaireUsageSession{
			ActivityId:   trans.Ptr(g.ActivityID),
			ActivityName: trans.Ptr(nameByID[g.ActivityID]),
			AnswerCount:  trans.Ptr(uint32(g.Count)),
		})
	}
	resp.AnswerCount = trans.Ptr(total)
	resp.IsUsed = trans.Ptr(total > 0)
	resp.Sessions = sessions
	return resp, nil
}

// wrapUsageErr 使用判定跨表查询错误归一（记日志 + 500）。
func (r *QuestionnaireRepo) wrapUsageErr(err error, msg string) error {
	r.log.Errorf("%s: %s", msg, err.Error())
	return adminV1.ErrorInternalServerError("%s", msg)
}

// Delete 批量删除问卷(LOCKED 校验在 service 层)。
func (r *QuestionnaireRepo) Delete(ctx context.Context, req *questionnaireV1.DeleteQuestionnaireRequest) error {
	if req == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	return r.BatchDelete(ctx, req.GetIds())
}

// BatchDelete 批量删除问卷(泛型不提供,手写;LOCKED 校验在 service 层)。
func (r *QuestionnaireRepo) BatchDelete(ctx context.Context, ids []uint32) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.entClient.Client().Questionnaire.Delete().
		Where(questionnaire.IDIn(ids...)).
		Exec(ctx)
	if err != nil {
		r.log.Errorf("batch delete questionnaires failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("batch delete questionnaires failed")
	}
	return nil
}

// Truncate 清空问卷表(仅维护场景)。
func (r *QuestionnaireRepo) Truncate(ctx context.Context) error {
	if _, err := r.entClient.Client().Questionnaire.Delete().Exec(ctx); err != nil {
		r.log.Errorf("failed to truncate questionnaires table: %s", err.Error())
		return adminV1.ErrorInternalServerError("truncate failed")
	}
	return nil
}
