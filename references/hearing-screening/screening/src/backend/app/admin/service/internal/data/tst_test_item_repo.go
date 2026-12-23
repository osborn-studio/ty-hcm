package data

import (
	"context"
	"strings"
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
	"go-wind-admin/app/admin/service/internal/data/ent/tsttestcomboitem"
	"go-wind-admin/app/admin/service/internal/data/ent/tsttestitem"
)

// TstTestItemRepo 测试条目仓储(TST-02/03)。
// 三个枚举字段一律经 enumConverterPairs 注册(RR-MAP-01);
// xml_mapping 写入经 nillableJSON 归一(RR-JSON-01)。
type TstTestItemRepo struct {
	entClient *entCrud.EntClient[*ent.Client]
	log       *log.Helper

	mapper             *mapper.CopierMapper[hearingtestV1.TestItem, ent.TstTestItem]
	dataTypeConverter  *mapper.EnumTypeConverter[hearingtestV1.DataType, tsttestitem.DataType]
	sideConverter      *mapper.EnumTypeConverter[hearingtestV1.Side, tsttestitem.Side]
	entryModeConverter *mapper.EnumTypeConverter[hearingtestV1.EntryMode, tsttestitem.EntryMode]

	repository *entCrud.Repository[
		ent.TstTestItemQuery, ent.TstTestItemSelect,
		ent.TstTestItemCreate, ent.TstTestItemCreateBulk,
		ent.TstTestItemUpdate, ent.TstTestItemUpdateOne,
		ent.TstTestItemDelete,
		predicate.TstTestItem,
		hearingtestV1.TestItem, ent.TstTestItem,
	]
}

// NewTstTestItemRepo 构造测试条目仓储并完成 mapper/converter/repository 初始化。
func NewTstTestItemRepo(ctx *bootstrap.Context, entClient *entCrud.EntClient[*ent.Client]) *TstTestItemRepo {
	repo := &TstTestItemRepo{
		log:       ctx.NewLoggerHelper("tst/test-item/repo/admin-service"),
		entClient: entClient,
		mapper:    mapper.NewCopierMapper[hearingtestV1.TestItem, ent.TstTestItem](),
		// 数据类型枚举转换器(data_type 字段)
		dataTypeConverter: mapper.NewEnumTypeConverter[hearingtestV1.DataType, tsttestitem.DataType](
			hearingtestV1.DataType_name,
			hearingtestV1.DataType_value,
		),
		// 侧别枚举转换器(side 字段)
		sideConverter: mapper.NewEnumTypeConverter[hearingtestV1.Side, tsttestitem.Side](
			hearingtestV1.Side_name,
			hearingtestV1.Side_value,
		),
		// 录入方式枚举转换器(entry_mode 字段)
		entryModeConverter: mapper.NewEnumTypeConverter[hearingtestV1.EntryMode, tsttestitem.EntryMode](
			hearingtestV1.EntryMode_name,
			hearingtestV1.EntryMode_value,
		),
	}
	// 初始化泛型仓储与 converter
	repo.init()
	return repo
}

// init 注册泛型仓储、共享 Time converter 与三个枚举 converter(RR-MAP-01 全组合助手)。
func (r *TstTestItemRepo) init() {
	r.repository = entCrud.NewRepository[
		ent.TstTestItemQuery, ent.TstTestItemSelect,
		ent.TstTestItemCreate, ent.TstTestItemCreateBulk,
		ent.TstTestItemUpdate, ent.TstTestItemUpdateOne,
		ent.TstTestItemDelete,
		predicate.TstTestItem,
		hearingtestV1.TestItem, ent.TstTestItem,
	](r.mapper)

	// 共享 Time converter
	r.mapper.AppendConverters(copierutil.NewTimeStringConverterPair())
	r.mapper.AppendConverters(copierutil.NewTimeTimestamppbConverterPair())
	// 三个枚举 converter 一律用共享助手(禁裸用 NewConverterPair,RR-MAP-01)
	r.mapper.AppendConverters(enumConverterPairs(r.dataTypeConverter))
	r.mapper.AppendConverters(enumConverterPairs(r.sideConverter))
	r.mapper.AppendConverters(enumConverterPairs(r.entryModeConverter))
}

// Client 暴露底层 ent 客户端(供 service 层开事务 WithTx)。
func (r *TstTestItemRepo) Client() *ent.Client {
	return r.entClient.Client()
}

// ToDTO 实体转 DTO(供 service 层聚合组装)。
func (r *TstTestItemRepo) ToDTO(e *ent.TstTestItem) *hearingtestV1.TestItem {
	return r.mapper.ToDTO(e)
}

// tstTestItemFuzzyColumns 条目名称做全模糊匹配的字段映射(name 同名列)。
// 背景:前端「条目名称」搜索框以裸键提交,go-crud 默认精确匹配,需改为 ILIKE '%kw%'。
var tstTestItemFuzzyColumns = []fuzzyColumn{
	{jsonKey: "name", column: tsttestitem.FieldName},
}

// fuzzyBuilder 条目名称全模糊预处理后,返回叠加了 ILIKE 谓词与泛型 where 谓词的查询构造器。
// 调用方须 defer 调用 restore 复原 req 的 query(保持请求不可变)。err 非空时 builder 不可用。
// 抽取自 Count/List 公共前置逻辑(满足方法行数红线)。
func (r *TstTestItemRepo) fuzzyBuilder(req *paginationV1.PagingRequest) (builder *ent.TstTestItemQuery, restore func(), err error) {
	// 全模糊预处理:改写 query 裸键 + 收集 ILIKE 谓词(命中字段已从泛型 EQ 剔除)
	fuzzySelectors, restore := applyFuzzyQuery(req, tstTestItemFuzzyColumns)
	builder = r.entClient.Client().TstTestItem.Query()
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

// buildFuzzyQueryOnly 仅叠加条目名称 ILIKE 谓词(供 List:分页/排序交泛型 ListWithPaging 处理,避免 where 重复)。
// 调用方须 defer 调用 restore 复原 req 的 query。
func (r *TstTestItemRepo) buildFuzzyQueryOnly(req *paginationV1.PagingRequest) (*ent.TstTestItemQuery, func()) {
	fuzzySelectors, restore := applyFuzzyQuery(req, tstTestItemFuzzyColumns)
	builder := r.entClient.Client().TstTestItem.Query()
	if len(fuzzySelectors) != 0 {
		builder.Modify(fuzzySelectors...)
	}
	return builder, restore
}

// Count 统计测试条目数量(支持条目名称全模糊)。
func (r *TstTestItemRepo) Count(ctx context.Context, req *paginationV1.PagingRequest) (*hearingtestV1.CountTestItemResponse, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 条目名称全模糊预处理 + 泛型 where 叠加
	builder, restore, err := r.fuzzyBuilder(req)
	defer restore()
	if err != nil {
		return nil, err
	}
	count, err := builder.Count(ctx)
	if err != nil {
		r.log.Errorf("query test item count failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query test item count failed")
	}
	return &hearingtestV1.CountTestItemResponse{Total: int64(count)}, nil
}

// List 分页查询测试条目列表(支持条目名称全模糊;被组合引用数由 service 层经 CountRefByItemIDs 聚合回填)。
func (r *TstTestItemRepo) List(ctx context.Context, req *paginationV1.PagingRequest) (*hearingtestV1.ListTestItemResponse, error) {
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
		return &hearingtestV1.ListTestItemResponse{Total: 0, Items: nil}, nil
	}
	return &hearingtestV1.ListTestItemResponse{Total: ret.Total, Items: ret.Items}, nil
}

// IsExist 判断测试条目是否存在。
func (r *TstTestItemRepo) IsExist(ctx context.Context, id uint32) (bool, error) {
	exist, err := r.entClient.Client().TstTestItem.Query().
		Where(tsttestitem.IDEQ(id)).
		Exist(ctx)
	if err != nil {
		r.log.Errorf("query test item exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// IsCodeExist 判断条目编码是否已存在(租户内,创建前置查重)。
func (r *TstTestItemRepo) IsCodeExist(ctx context.Context, code string) (bool, error) {
	exist, err := r.entClient.Client().TstTestItem.Query().
		Where(tsttestitem.CodeEQ(code)).
		Exist(ctx)
	if err != nil {
		r.log.Errorf("query test item code exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// IsNameExistInType 判断条目名称在同类型内是否已存在(排除自身)。
func (r *TstTestItemRepo) IsNameExistInType(ctx context.Context, typeID uint32, name string, excludeID uint32) (bool, error) {
	builder := r.entClient.Client().TstTestItem.Query().
		Where(tsttestitem.TestTypeIDEQ(typeID), tsttestitem.NameEQ(name))
	// 更新场景排除自身
	if excludeID > 0 {
		builder.Where(tsttestitem.IDNEQ(excludeID))
	}
	exist, err := builder.Exist(ctx)
	if err != nil {
		r.log.Errorf("query test item name exist failed: %s", err.Error())
		return false, adminV1.ErrorInternalServerError("query exist failed")
	}
	return exist, nil
}

// Get 查询测试条目详情(支持 view_mask 列投影)。
func (r *TstTestItemRepo) Get(ctx context.Context, req *hearingtestV1.GetTestItemRequest) (*hearingtestV1.TestItem, error) {
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().TstTestItem.Query()
	// 按 oneof query_by 组装条件
	var whereCond []func(s *sql.Selector)
	switch req.QueryBy.(type) {
	default:
	case *hearingtestV1.GetTestItemRequest_Id:
		whereCond = append(whereCond, tsttestitem.IDEQ(req.GetId()))
	}
	return r.repository.Get(ctx, builder, req.GetViewMask(), whereCond...)
}

// GetByIDs 按 ID 列表批量查询条目实体(供组合校验/详情组装/预览,避免 N+1)。
func (r *TstTestItemRepo) GetByIDs(ctx context.Context, ids []uint32) ([]*ent.TstTestItem, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	entities, err := r.entClient.Client().TstTestItem.Query().
		Where(tsttestitem.IDIn(ids...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query test items by ids failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query data failed")
	}
	return entities, nil
}

// GetByCodes 按编码批量查询条目实体(预置种子幂等判存/取 ID,单次 IN 查询)。
func (r *TstTestItemRepo) GetByCodes(ctx context.Context, codes []string) ([]*ent.TstTestItem, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	entities, err := r.entClient.Client().TstTestItem.Query().
		Where(tsttestitem.CodeIn(codes...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query test items by codes failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query data failed")
	}
	return entities, nil
}

// GetOneForUpdate 事务内按 ID 加行锁取条目(引用态守卫防 TOCTOU)。
func (r *TstTestItemRepo) GetOneForUpdate(ctx context.Context, tx *ent.Tx, id uint32) (*ent.TstTestItem, error) {
	return tx.TstTestItem.Query().
		Where(tsttestitem.IDEQ(id)).
		ForUpdate().
		Only(ctx)
}

// CountByTypeIDs 按类型聚合条目计数(类型列表展示/类型删除守卫,单次 GroupBy 禁循环查库)。
func (r *TstTestItemRepo) CountByTypeIDs(ctx context.Context, typeIDs []uint32) (map[uint32]uint32, error) {
	if len(typeIDs) == 0 {
		return map[uint32]uint32{}, nil
	}
	var rows []struct {
		TestTypeID uint32 `json:"test_type_id"`
		Count      uint32 `json:"count"`
	}
	err := r.entClient.Client().TstTestItem.Query().
		Where(tsttestitem.TestTypeIDIn(typeIDs...)).
		GroupBy(tsttestitem.FieldTestTypeID).
		Aggregate(ent.Count()).
		Scan(ctx, &rows)
	if err != nil {
		r.log.Errorf("count test items by type failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("count items failed")
	}
	// 组装类型ID→条目数映射
	result := make(map[uint32]uint32, len(rows))
	for _, row := range rows {
		result[row.TestTypeID] = row.Count
	}
	return result, nil
}

// CountRefByItemIDs 按条目聚合被组合引用数(条目列表展示,单次 GroupBy)。
func (r *TstTestItemRepo) CountRefByItemIDs(ctx context.Context, itemIDs []uint32) (map[uint32]uint32, error) {
	if len(itemIDs) == 0 {
		return map[uint32]uint32{}, nil
	}
	var rows []struct {
		TestItemID uint32 `json:"test_item_id"`
		Count      uint32 `json:"count"`
	}
	err := r.entClient.Client().TstTestComboItem.Query().
		Where(tsttestcomboitem.TestItemIDIn(itemIDs...)).
		GroupBy(tsttestcomboitem.FieldTestItemID).
		Aggregate(ent.Count()).
		Scan(ctx, &rows)
	if err != nil {
		r.log.Errorf("count item combo refs failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("count refs failed")
	}
	// 组装条目ID→被引用数映射
	result := make(map[uint32]uint32, len(rows))
	for _, row := range rows {
		result[row.TestItemID] = row.Count
	}
	return result, nil
}

// RefComboIDsByItemIDs 批量反查条目被哪些组合引用(引用态守卫报错清单,单次 IN 查询)。
func (r *TstTestItemRepo) RefComboIDsByItemIDs(ctx context.Context, itemIDs []uint32) (map[uint32][]uint32, error) {
	if len(itemIDs) == 0 {
		return map[uint32][]uint32{}, nil
	}
	rows, err := r.entClient.Client().TstTestComboItem.Query().
		Where(tsttestcomboitem.TestItemIDIn(itemIDs...)).
		All(ctx)
	if err != nil {
		r.log.Errorf("query item combo refs failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("query refs failed")
	}
	// 组装条目ID→引用组合ID列表映射
	result := make(map[uint32][]uint32, len(itemIDs))
	for _, row := range rows {
		result[row.TestItemID] = append(result[row.TestItemID], row.ComboID)
	}
	return result, nil
}

// applyScalarCreateFields 创建字段映射·标量部分(与 applyConfigCreateFields 合计覆盖全字段)。
func (r *TstTestItemRepo) applyScalarCreateFields(builder *ent.TstTestItemCreate, data *hearingtestV1.TestItem) {
	builder.SetTestTypeID(data.GetTestTypeId()).
		SetName(data.GetName()).
		SetCode(data.GetCode()).
		SetNillableDataType(r.dataTypeConverter.ToEntity(data.DataType)).
		SetNillableUnit(data.Unit).
		SetNillableSide(r.sideConverter.ToEntity(data.Side)).
		SetNillableEntryMode(r.entryModeConverter.ToEntity(data.EntryMode)).
		SetNillableIsPreset(data.IsPreset).
		SetNillableRemark(data.Remark).
		SetNillableSortOrder(data.SortOrder).
		SetNillableIsEnabled(data.IsEnabled).
		SetNillableCreatedBy(data.CreatedBy).
		SetCreatedAt(time.Now())
}

// applyConfigCreateFields 创建字段映射·校验配置部分(范围/小数位/文本上限/选项/映射)。
func (r *TstTestItemRepo) applyConfigCreateFields(builder *ent.TstTestItemCreate, data *hearingtestV1.TestItem) {
	builder.SetNillableValueMin(data.ValueMin).
		SetNillableValueMax(data.ValueMax).
		SetNillableDecimals(data.Decimals).
		SetNillableTextMaxLen(data.TextMaxLen).
		// jsonb 空串归一为 NULL(RR-JSON-01)
		SetNillableXMLMapping(nillableJSON(data.XmlMapping))
	// 枚举选项(仅 ENUM,类型化 JSON)
	if len(data.GetEnumOptions()) > 0 {
		builder.SetEnumOptions(data.GetEnumOptions())
	}
	// 显式指定 ID(导入场景)
	if data.Id != nil {
		builder.SetID(data.GetId())
	}
}

// Create 创建测试条目(data_type 分支校验在 service 层)。
func (r *TstTestItemRepo) Create(ctx context.Context, req *hearingtestV1.CreateTestItemRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	builder := r.entClient.Client().TstTestItem.Create()
	r.applyScalarCreateFields(builder, req.Data)
	r.applyConfigCreateFields(builder, req.Data)
	if err := builder.Exec(ctx); err != nil {
		r.log.Errorf("insert test item failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("insert test item failed")
	}
	return nil
}

// applyScalarUpdateSetter 更新字段映射·标量部分(code/is_preset Immutable 无 setter)。
func (r *TstTestItemRepo) applyScalarUpdateSetter(builder *ent.TstTestItemUpdate, dto *hearingtestV1.TestItem) {
	builder.
		SetNillableTestTypeID(dto.TestTypeId).
		SetNillableName(dto.Name).
		SetNillableDataType(r.dataTypeConverter.ToEntity(dto.DataType)).
		SetNillableUnit(dto.Unit).
		SetNillableSide(r.sideConverter.ToEntity(dto.Side)).
		SetNillableEntryMode(r.entryModeConverter.ToEntity(dto.EntryMode)).
		SetNillableRemark(dto.Remark).
		SetNillableSortOrder(dto.SortOrder).
		SetNillableIsEnabled(dto.IsEnabled).
		SetNillableUpdatedBy(dto.UpdatedBy).
		SetUpdatedAt(time.Now())
}

// applyConfigUpdateSetter 更新字段映射·校验配置部分(支持映射/选项显式清空)。
func (r *TstTestItemRepo) applyConfigUpdateSetter(builder *ent.TstTestItemUpdate, dto *hearingtestV1.TestItem) {
	builder.SetNillableValueMin(dto.ValueMin).
		SetNillableValueMax(dto.ValueMax).
		SetNillableDecimals(dto.Decimals).
		SetNillableTextMaxLen(dto.TextMaxLen)
	// 映射配置:显式送空串=清空为 NULL,非空经 RR-JSON-01 归一后写入
	if dto.XmlMapping != nil && strings.TrimSpace(dto.GetXmlMapping()) == "" {
		builder.ClearXMLMapping()
	} else {
		builder.SetNillableXMLMapping(nillableJSON(dto.XmlMapping))
	}
	// 枚举选项:显式送空列表=清空(data_type 变更场景),非空覆盖
	if dto.EnumOptions != nil && len(dto.EnumOptions) == 0 {
		builder.ClearEnumOptions()
	} else if len(dto.GetEnumOptions()) > 0 {
		builder.SetEnumOptions(dto.GetEnumOptions())
	}
}

// Update 更新测试条目(泛型 UpdateX 支持 update_mask;引用态守卫在 service 层事务内做)。
func (r *TstTestItemRepo) Update(ctx context.Context, req *hearingtestV1.UpdateTestItemRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetId() == 0 {
		return adminV1.ErrorBadRequest("id is required")
	}
	builder := r.entClient.Client().TstTestItem.Update()
	// 复用泛型更新(含字段掩码 + 公共 setter)
	return r.repository.UpdateX(ctx, builder, req.Data, req.GetUpdateMask(),
		func(dto *hearingtestV1.TestItem) {
			r.applyScalarUpdateSetter(builder, dto)
			r.applyConfigUpdateSetter(builder, dto)
		},
		func(s *sql.Selector) {
			s.Where(sql.EQ(tsttestitem.FieldID, req.GetId()))
		},
	)
}

// UpdateWithTx 在指定事务内更新条目(供引用态守卫复用同一 tx,关闭 TOCTOU)。
func (r *TstTestItemRepo) UpdateWithTx(ctx context.Context, tx *ent.Tx, req *hearingtestV1.UpdateTestItemRequest) error {
	if req == nil || req.Data == nil {
		return adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetId() == 0 {
		return adminV1.ErrorBadRequest("id is required")
	}
	builder := tx.TstTestItem.Update()
	// 复用泛型更新(事务内 builder + 公共 setter)
	return r.repository.UpdateX(ctx, builder, req.Data, req.GetUpdateMask(),
		func(dto *hearingtestV1.TestItem) {
			r.applyScalarUpdateSetter(builder, dto)
			r.applyConfigUpdateSetter(builder, dto)
		},
		func(s *sql.Selector) {
			s.Where(sql.EQ(tsttestitem.FieldID, req.GetId()))
		},
	)
}

// BatchDeleteWithTx 在指定事务内批量删除条目(供引用守卫整批原子删除)。
func (r *TstTestItemRepo) BatchDeleteWithTx(ctx context.Context, tx *ent.Tx, ids []uint32) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := tx.TstTestItem.Delete().Where(tsttestitem.IDIn(ids...)).Exec(ctx); err != nil {
		r.log.Errorf("batch delete test items with tx failed: %s", err.Error())
		return adminV1.ErrorInternalServerError("batch delete test items failed")
	}
	return nil
}
