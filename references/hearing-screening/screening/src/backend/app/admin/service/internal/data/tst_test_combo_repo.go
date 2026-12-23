package data

import (
	"context"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"
	entCrud "github.com/tx7do/go-crud/entgo"

	"github.com/tx7do/go-utils/copierutil"
	"github.com/tx7do/go-utils/mapper"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	hearingtestV1 "go-wind-admin/api/gen/go/hearingtest/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/actactivity"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/testresult"
	"go-wind-admin/app/admin/service/internal/data/ent/tsttestcombo"
)

// TstTestComboRepo 测试组合仓储(TST-05~TST-11),镜像 QuestionnaireRepo 生命周期实现。
// status/source_type 枚举经 enumConverterPairs 注册(RR-MAP-01)。
type TstTestComboRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper          *mapper.CopierMapper[hearingtestV1.TestCombo, ent.TstTestCombo]
	statusConverter *mapper.EnumTypeConverter[hearingtestV1.TestComboStatus, tsttestcombo.Status]
	sourceConverter *mapper.EnumTypeConverter[hearingtestV1.ComboSourceType, tsttestcombo.SourceType]

	repository *entCrud.Repository[
		ent.TstTestComboQuery, ent.TstTestComboSelect,
		ent.TstTestComboCreate, ent.TstTestComboCreateBulk,
		ent.TstTestComboUpdate, ent.TstTestComboUpdateOne,
		ent.TstTestComboDelete,
		predicate.TstTestCombo,
		hearingtestV1.TestCombo, ent.TstTestCombo,
	]
}

// NewTstTestComboRepo 构造测试组合仓储并完成 mapper/converter/repository 初始化。
func NewTstTestComboRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *TstTestComboRepo {
	repo := &TstTestComboRepo{
		log:       ctx.NewLoggerHelper("tst/test-combo/repo/admin-service"),
		entClient: entClient,
		mapper:    mapper.NewCopierMapper[hearingtestV1.TestCombo, ent.TstTestCombo](),
		// 生命周期状态枚举转换器(status 字段)
		statusConverter: mapper.NewEnumTypeConverter[hearingtestV1.TestComboStatus, tsttestcombo.Status](
			hearingtestV1.TestComboStatus_name,
			hearingtestV1.TestComboStatus_value,
		),
		// 溯源类型枚举转换器(source_type 字段)
		sourceConverter: mapper.NewEnumTypeConverter[hearingtestV1.ComboSourceType, tsttestcombo.SourceType](
			hearingtestV1.ComboSourceType_name,
			hearingtestV1.ComboSourceType_value,
		),
	}
	// 初始化泛型仓储与 converter
	repo.init()
	return repo
}

// init 注册泛型仓储、共享 Time converter 与两个枚举 converter(RR-MAP-01 全组合助手)。
func (r *TstTestComboRepo) init() {
	r.repository = entCrud.NewRepository[
		ent.TstTestComboQuery, ent.TstTestComboSelect,
		ent.TstTestComboCreate, ent.TstTestComboCreateBulk,
		ent.TstTestComboUpdate, ent.TstTestComboUpdateOne,
		ent.TstTestComboDelete,
		predicate.TstTestCombo,
		hearingtestV1.TestCombo, ent.TstTestCombo,
	](r.mapper)

	// 共享 Time converter
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	// 枚举 converter 一律用共享助手(禁裸用 NewConverterPair,RR-MAP-01)
	r.mapper.AppendConverters(enumConverterPairs(r.statusConverter))
	r.mapper.AppendConverters(enumConverterPairs(r.sourceConverter))
}

// Client 暴露底层 ent 客户端(供 service 层开事务做乐观锁/守卫)。
func (r *TstTestComboRepo) Client() *ent.Client {
	return r.entClient.Client()
}

// ToDTO 实体转 DTO(供 clone/publish 等直接操作实体的场景)。
func (r *TstTestComboRepo) ToDTO(e *ent.TstTestCombo) *hearingtestV1.TestCombo {
	return r.mapper.ToDTO(e)
}

// tstTestComboFuzzyColumns 组合名称做全模糊匹配的字段映射(name 同名列)。
// 背景:前端「组合名称」搜索框以裸键提交,go-crud 默认精确匹配,需改为 ILIKE '%kw%'。
var tstTestComboFuzzyColumns = []fuzzyColumn{
	{jsonKey: "name", column: tsttestcombo.FieldName},
}

// fuzzyBuilder 组合名称全模糊预处理后,返回叠加了 ILIKE 谓词与泛型 where 谓词的查询构造器。
// 调用方须 defer 调用 restore 复原 req 的 query(保持请求不可变)。err 非空时 builder 不可用。
// 抽取自 Count/List 公共前置逻辑(满足方法行数红线)。
func (r *TstTestComboRepo) fuzzyBuilder(req *paginationV1.PagingRequest) (builder *ent.TstTestComboQuery, restore func(), err error) {
	// 全模糊预处理:改写 query 裸键 + 收集 ILIKE 谓词(命中字段已从泛型 EQ 剔除)
	fuzzySelectors, restore := applyFuzzyQuery(req, tstTestComboFuzzyColumns)
	builder = r.entClient.Client().TstTestCombo.Query()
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

// buildFuzzyQueryOnly 仅叠加组合名称 ILIKE 谓词(供 List:分页/排序交泛型 ListWithPaging 处理,避免 where 重复)。
// 调用方须 defer 调用 restore 复原 req 的 query。
func (r *TstTestComboRepo) buildFuzzyQueryOnly(req *paginationV1.PagingRequest) (*ent.TstTestComboQuery, func()) {
	fuzzySelectors, restore := applyFuzzyQuery(req, tstTestComboFuzzyColumns)
	builder := r.entClient.Client().TstTestCombo.Query()
	if len(fuzzySelectors) != 0 {
		builder.Modify(fuzzySelectors...)
	}
	return builder, restore
}

// Count 统计测试组合数量(支持组合名称全模糊)。
func (r *TstTestComboRepo) Count(ctx context.Context, req *paginationV1.PagingRequest) (*hearingtestV1.CountTestComboResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 组合名称全模糊预处理 + 泛型 where 叠加
	builder, restore, err := r.fuzzyBuilder(req)
	defer restore()
	if err != nil {
		return nil, err
	}
	count, err := builder.Count(ctx)
	if err != nil {
		r.log.Errorf("query test combo count failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query test combo count failed")
	}
	return &hearingtestV1.CountTestComboResponse{Total: int64(count)}, nil
}

// List 分页查询测试组合列表(支持组合名称全模糊;is_template/status 过滤仍经 PagingRequest query)。
func (r *TstTestComboRepo) List(ctx context.Context, req *paginationV1.PagingRequest) (*hearingtestV1.ListTestComboResponse, error) {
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
		return &hearingtestV1.ListTestComboResponse{Total: 0, Items: nil}, nil
	}
	return &hearingtestV1.ListTestComboResponse{Total: ret.Total, Items: ret.Items}, nil
}

// IsExist 判断测试组合是否存在。
func (r *TstTestComboRepo) IsExist(ctx context.Context, id uint32) (bool, error) {
	exist, err := r.entClient.Client().TstTestCombo.Query().
		Where(tsttestcombo.IDEQ(id)).
		Exist(ctx)
	if err != nil {
		r.log.Errorf("query test combo exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// IsNameExist 判断组合名称在"模板/非模板"命名空间内是否已存在(排除自身)。
func (r *TstTestComboRepo) IsNameExist(ctx context.Context, name string, isTemplate bool, excludeID uint32) (bool, error) {
	builder := r.entClient.Client().TstTestCombo.Query().
		Where(tsttestcombo.NameEQ(name), tsttestcombo.IsTemplateEQ(isTemplate))
	// 更新场景排除自身
	if excludeID > 0 {
		builder.Where(tsttestcombo.IDNEQ(excludeID))
	}
	exist, err := builder.Exist(ctx)
	if err != nil {
		r.log.Errorf("query test combo name exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// Get 查询测试组合详情(支持 view_mask 列投影;条目挂载由 service 层组装)。
func (r *TstTestComboRepo) Get(ctx context.Context, req *hearingtestV1.GetTestComboRequest) (*hearingtestV1.TestCombo, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().TstTestCombo.Query()
	// 按 oneof query_by 组装条件
	var whereCond []func(s *sql.Selector)
	switch req.QueryBy.(type) {
	default:
	case *hearingtestV1.GetTestComboRequest_Id:
		whereCond = append(whereCond, tsttestcombo.IDEQ(req.GetId()))
	}
	return r.repository.Get(ctx, builder, req.GetViewMask(), whereCond...)
}

// GetOne 按 ID 查询组合实体(供 clone/守卫读取当前态)。
func (r *TstTestComboRepo) GetOne(ctx context.Context, id uint32) (*ent.TstTestCombo, error) {
	entity, err := r.entClient.Client().TstTestCombo.Query().
		Where(tsttestcombo.IDEQ(id)).
		Only(ctx)
	if err != nil {
		// 不存在与查询失败区分交由调用方(ent.IsNotFound)
		return nil, err
	}
	return entity, nil
}

// GetOneForUpdate 事务内按 ID 加行锁取组合(乐观锁校验/生命周期守卫防 TOCTOU)。
func (r *TstTestComboRepo) GetOneForUpdate(ctx context.Context, tx *ent.Tx, id uint32) (*ent.TstTestCombo, error) {
	return tx.TstTestCombo.Query().
		Where(tsttestcombo.IDEQ(id)).
		ForUpdate().
		Only(ctx)
}

// GetByIDs 按 ID 列表批量取组合实体(DAT 场次清单组合名装饰,禁 N+1;计划 220945 附加读方法)。
func (r *TstTestComboRepo) GetByIDs(ctx context.Context, ids []uint32) ([]*ent.TstTestCombo, error) {
	// 空入参防全表
	if len(ids) == 0 {
		return nil, nil
	}
	return r.entClient.Client().TstTestCombo.Query().
		Where(tsttestcombo.IDIn(ids...)).
		All(ctx)
}

// newCreate 组装组合创建构造器(DTO → ent create)。
func (r *TstTestComboRepo) newCreate(data *hearingtestV1.TestCombo) *ent.TstTestComboCreate {
	builder := r.entClient.Client().TstTestCombo.Create().
		SetName(data.GetName()).
		SetNillableDescription(data.Description).
		SetNillableIsTemplate(data.IsTemplate).
		SetNillableStatus(r.statusConverter.ToEntity(data.Status)).
		SetNillableStructVersion(data.StructVersion).
		SetNillableLockVersion(data.LockVersion).
		SetNillableSourceType(r.sourceConverter.ToEntity(data.SourceType)).
		SetNillableSourceID(data.SourceId).
		SetNillableIsPreset(data.IsPreset).
		SetNillableIsEnabled(data.IsEnabled).
		SetNillableCreatedBy(data.CreatedBy).
		SetCreatedAt(time.Now())
	// 显式指定 ID(导入场景);published_at/by、locked_at 新建留空由流程写
	if data.Id != nil {
		builder.SetID(data.GetId())
	}
	return builder
}

// Create 创建测试组合(TST-05)。
func (r *TstTestComboRepo) Create(ctx context.Context, req *hearingtestV1.CreateTestComboRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if err := r.newCreate(req.Data).Exec(ctx); err != nil {
		r.log.Errorf("insert test combo failed: %s", err.Error())
		// 唯一索引冲突(tenant,name,is_template)→ 409;其余 → 500
		return toConflictOr500(err, "组合名称已存在", "insert test combo failed")
	}
	return nil
}

// CreateWithTx 在指定事务内创建组合并返回实体(供模板/复制深拷贝复用同一 tx)。
// 克隆副本强制重置发布/锁定留痕(published_at/by、locked_at 留空,lock_version=0)。
func (r *TstTestComboRepo) CreateWithTx(ctx context.Context, tx *ent.Tx, data *hearingtestV1.TestCombo) (*ent.TstTestCombo, error) {
	if data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := tx.TstTestCombo.Create().
		SetName(data.GetName()).
		SetNillableDescription(data.Description).
		SetNillableIsTemplate(data.IsTemplate).
		SetNillableStatus(r.statusConverter.ToEntity(data.Status)).
		SetNillableStructVersion(data.StructVersion).
		SetNillableLockVersion(trans.Ptr(uint32(0))).
		SetNillableSourceType(r.sourceConverter.ToEntity(data.SourceType)).
		SetNillableSourceID(data.SourceId).
		SetNillableIsPreset(data.IsPreset).
		SetNillableIsEnabled(data.IsEnabled).
		SetNillableCreatedBy(data.CreatedBy).
		SetCreatedAt(time.Now())
	entity, err := builder.Save(ctx)
	if err != nil {
		r.log.Errorf("create test combo with tx failed: %s", err.Error())
		// 深拷贝路径名称冲突 → 409;其余 → 500
		return nil, toConflictOr500(err, "组合名称已存在", "create test combo failed")
	}
	return entity, nil
}

// applyUpdateSetter 公共元信息字段映射(仅名称/说明/启用;不含版本号,由乐观锁逻辑管理;
// is_template/status/source_* 不经用户更新路径写入,TSM-05 守卫)。
func (r *TstTestComboRepo) applyUpdateSetter(builder *ent.TstTestComboUpdate, dto *hearingtestV1.TestCombo) {
	builder.
		SetNillableName(dto.Name).
		SetNillableDescription(dto.Description).
		SetNillableIsEnabled(dto.IsEnabled).
		SetNillableUpdatedBy(dto.UpdatedBy).
		SetUpdatedAt(time.Now())
}

// UpdateWithTx 在指定事务内更新组合元信息,自增 lock_version(乐观锁),按需自增 struct_version。
// current 为 FOR UPDATE 读到的当前实体;乐观锁版本比对在 service 层前置完成。
func (r *TstTestComboRepo) UpdateWithTx(ctx context.Context, tx *ent.Tx, req *hearingtestV1.UpdateTestComboRequest, current *ent.TstTestCombo, bumpStruct bool) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetId() == 0 {
		return adminV1.ErrorBadRequest("id is required")
	}
	builder := tx.TstTestCombo.Update()
	// 复用泛型更新(事务内 + 公共 setter + 版本 bump)
	return r.repository.UpdateX(ctx, builder, req.Data, req.GetUpdateMask(),
		func(dto *hearingtestV1.TestCombo) {
			r.applyUpdateSetter(builder, dto)
			// 乐观锁版本自增(每次 UPDATE +1)
			builder.SetLockVersion(current.LockVersion + 1)
			// 结构变更自增 struct_version(ACT 快照锚点)
			if bumpStruct {
				builder.SetStructVersion(current.StructVersion + 1)
			}
		},
		func(s *sql.Selector) {
			// 乐观锁 WHERE:id + lock_version 双条件,版本不符 0 行更新
			s.Where(sql.EQ(tsttestcombo.FieldID, req.GetId()))
			s.Where(sql.EQ(tsttestcombo.FieldLockVersion, current.LockVersion))
		},
	)
}

// BumpVersionsInTx 在事务内自增版本号(条目全量替换后调用:乐观锁+1,结构+1)。
// 返回影响行数(0=乐观锁冲突,由调用方转 409)。
func (r *TstTestComboRepo) BumpVersionsInTx(ctx context.Context, tx *ent.Tx, comboID uint32, currentLockVersion, currentStructVersion, operatorID uint32) (int, error) {
	n, err := tx.TstTestCombo.Update().
		Where(
			tsttestcombo.IDEQ(comboID),
			tsttestcombo.LockVersionEQ(currentLockVersion),
		).
		SetLockVersion(currentLockVersion + 1).
		SetStructVersion(currentStructVersion + 1).
		SetUpdatedBy(operatorID).
		SetUpdatedAt(time.Now()).
		Save(ctx)
	if err != nil {
		r.log.Errorf("bump combo versions failed: %s", err.Error())
		return 0, adminV1.ErrorInternalServerError("bump combo versions failed")
	}
	return n, nil
}

// PublishInTx 在事务内将组合置为 PUBLISHED 并写发布留痕(前置校验在 service 层 FOR UPDATE 下完成)。
func (r *TstTestComboRepo) PublishInTx(ctx context.Context, tx *ent.Tx, id, operatorID uint32) error {
	if _, err := tx.TstTestCombo.Update().
		Where(tsttestcombo.IDEQ(id)).
		SetStatus(tsttestcombo.StatusPublished).
		SetPublishedAt(time.Now()).
		SetPublishedBy(operatorID).
		Save(ctx); err != nil {
		r.log.Errorf("publish test combo failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("publish test combo failed")
	}
	return nil
}

// UnpublishInTx 在事务内将组合撤回为 DRAFT(保留 published_at/published_by 作历史留痕)。
func (r *TstTestComboRepo) UnpublishInTx(ctx context.Context, tx *ent.Tx, id uint32) error {
	if _, err := tx.TstTestCombo.Update().
		Where(tsttestcombo.IDEQ(id)).
		SetStatus(tsttestcombo.StatusDraft).
		Save(ctx); err != nil {
		r.log.Errorf("unpublish test combo failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("unpublish test combo failed")
	}
	return nil
}

// MarkUsedInTx 跨模块 hook(DAT 首条检测数据):UPDATE status=LOCKED,locked_at
// WHERE status<>LOCKED AND is_template=false。返回影响行数(0 视为幂等成功)。事务由调用方开。
func (r *TstTestComboRepo) MarkUsedInTx(ctx context.Context, tx *ent.Tx, id uint32) (int, error) {
	n, err := tx.TstTestCombo.Update().
		Where(
			tsttestcombo.IDEQ(id),
			tsttestcombo.StatusNEQ(tsttestcombo.StatusLocked),
			tsttestcombo.IsTemplateEQ(false),
		).
		SetStatus(tsttestcombo.StatusLocked).
		SetLockedAt(time.Now()).
		Save(ctx)
	if err != nil {
		r.log.Errorf("mark test combo used failed: %s", err.Error())
		return 0, adminV1.ErrorInternalServerError("mark test combo used failed")
	}
	return n, nil
}

// ExistsUsed 跨表 EXISTS：组合被存活活动引用且该活动名下已产生检测数据（D-06 AND，PRD §4.10）。
// test_results 无 combo 列，经 activity.test_combo_id=X → activity.code → test_result.activity_code 字符串桥。
// 租户由 Query 侧 TenantPrivacy 自动注入。
func (r *TstTestComboRepo) ExistsUsed(ctx context.Context, comboID uint32) (bool, error) {
	// ① 引用该组合的存活活动的非空 code 集（草稿活动 code 可空 → 无检测数据）
	codes, err := r.refActivityCodes(ctx, comboID)
	if err != nil {
		return false, err
	}
	if len(codes) == 0 {
		return false, nil
	}
	// ② 这些活动名下是否已产生检测数据
	exists, err := r.entClient.Client().TestResult.Query().
		Where(testresult.ActivityCodeIn(codes...)).
		Exist(ctx)
	if err != nil {
		return false, r.wrapUsageErr(err, "查询检测数据存在性失败")
	}
	return exists, nil
}

// CountActivityRefs 组合被存活活动引用数（删除守卫，PRD §4.10：无论活动状态）。
func (r *TstTestComboRepo) CountActivityRefs(ctx context.Context, comboID uint32) (uint32, error) {
	cnt, err := r.entClient.Client().ActActivity.Query().
		Where(actactivity.TestComboIDEQ(comboID), actactivity.DeletedTokenEQ(0)).
		Count(ctx)
	if err != nil {
		return 0, r.wrapUsageErr(err, "统计组合引用活动数失败")
	}
	return uint32(cnt), nil
}

// AggregateUsage 跨表聚合组合使用情况（引用活动明细 + 各场次去重检测人数 + 合计人次，PRD §4.11；单次 GroupBy 禁 N+1）。
func (r *TstTestComboRepo) AggregateUsage(ctx context.Context, comboID uint32) (*hearingtestV1.TestComboUsageResponse, error) {
	// ① 引用该组合的存活活动（code + name + 起止时间）
	acts, err := r.entClient.Client().ActActivity.Query().
		Where(actactivity.TestComboIDEQ(comboID), actactivity.DeletedTokenEQ(0)).
		All(ctx)
	if err != nil {
		return nil, r.wrapUsageErr(err, "查询引用活动失败")
	}
	resp := &hearingtestV1.TestComboUsageResponse{
		TotalSubjectCount: trans.Ptr(uint64(0)),
		Degraded:          trans.Ptr(false),
		Activities:        []*hearingtestV1.TestComboUsageActivity{},
	}
	// 按 code 建活动索引（仅有 code 的活动可能有检测数据）
	codes := make([]string, 0, len(acts))
	actByCode := make(map[string]*ent.ActActivity, len(acts))
	for _, a := range acts {
		if a.Code == nil || *a.Code == "" {
			continue
		}
		codes = append(codes, *a.Code)
		actByCode[*a.Code] = a
	}
	if len(codes) == 0 {
		return resp, nil
	}
	// ② 按 activity_code 分组统计去重检测人数（一次 GroupBy + COUNT(DISTINCT subject_id)）
	var grp []struct {
		ActivityCode string `json:"activity_code"`
		Count        int    `json:"count"`
	}
	if err = r.entClient.Client().TestResult.Query().
		Where(testresult.ActivityCodeIn(codes...)).
		GroupBy(testresult.FieldActivityCode).
		Aggregate(func(s *sql.Selector) string {
			return sql.As(fmt.Sprintf("COUNT(DISTINCT %s)", s.C(testresult.FieldSubjectID)), "count")
		}).
		Scan(ctx, &grp); err != nil {
		return nil, r.wrapUsageErr(err, "聚合检测人数失败")
	}
	// ③ 组装场次明细（仅列有数据的场次）+ 合计人次（各场次之和，PRD §4.11 验收 10+20=30）
	var total uint64
	activities := make([]*hearingtestV1.TestComboUsageActivity, 0, len(grp))
	for _, g := range grp {
		a := actByCode[g.ActivityCode]
		if a == nil || g.Count == 0 {
			continue
		}
		total += uint64(g.Count)
		activities = append(activities, &hearingtestV1.TestComboUsageActivity{
			ActivityId:   trans.Ptr(a.ID),
			ActivityName: trans.Ptr(ptrToStringLocal(a.Name)),
			SessionRange: trans.Ptr(formatSessionRange(a.StartDate, a.EndDate)),
			SubjectCount: trans.Ptr(uint32(g.Count)),
		})
	}
	resp.Activities = activities
	resp.TotalSubjectCount = trans.Ptr(total)
	return resp, nil
}

// refActivityCodes 引用该组合的存活活动的非空 code 集（ExistsUsed 复用）。
func (r *TstTestComboRepo) refActivityCodes(ctx context.Context, comboID uint32) ([]string, error) {
	acts, err := r.entClient.Client().ActActivity.Query().
		Where(actactivity.TestComboIDEQ(comboID), actactivity.DeletedTokenEQ(0)).
		Select(actactivity.FieldCode).
		All(ctx)
	if err != nil {
		return nil, r.wrapUsageErr(err, "查询引用活动失败")
	}
	codes := make([]string, 0, len(acts))
	for _, a := range acts {
		if a.Code != nil && *a.Code != "" {
			codes = append(codes, *a.Code)
		}
	}
	return codes, nil
}

// wrapUsageErr 使用判定跨表查询错误归一（记日志 + 500）。
func (r *TstTestComboRepo) wrapUsageErr(err error, msg string) error {
	r.log.Errorf("%s: %s", msg, err.Error())
	return adminV1.ErrorInternalServerError("%s", msg)
}

// formatSessionRange 拼活动起止日期为展示串（nil 段以空串占位）。
func formatSessionRange(start, end *time.Time) string {
	s, e := "", ""
	if start != nil {
		s = start.Format("2006-01-02")
	}
	if end != nil {
		e = end.Format("2006-01-02")
	}
	// 起止皆空 → 空串（前端不展示场次区间）
	if s == "" && e == "" {
		return ""
	}
	return s + " ~ " + e
}

// BatchDeleteWithTx 在事务内批量删除组合(守卫通过后与挂载清理同事务原子提交)。
func (r *TstTestComboRepo) BatchDeleteWithTx(ctx context.Context, tx *ent.Tx, ids []uint32) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := tx.TstTestCombo.Delete().
		Where(tsttestcombo.IDIn(ids...)).
		Exec(ctx); err != nil {
		r.log.Errorf("batch delete test combos(tx) failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("batch delete test combos failed")
	}
	return nil
}

// GetByIDsForUpdate 事务内按 ID 列表加行锁批量取组合(批量删除守卫防 TOCTOU)。
func (r *TstTestComboRepo) GetByIDsForUpdate(ctx context.Context, tx *ent.Tx, ids []uint32) ([]*ent.TstTestCombo, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	entities, err := tx.TstTestCombo.Query().
		Where(tsttestcombo.IDIn(ids...)).
		ForUpdate().
		All(ctx)
	if err != nil {
		r.log.Errorf("query test combos for update failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query data failed")
	}
	return entities, nil
}
