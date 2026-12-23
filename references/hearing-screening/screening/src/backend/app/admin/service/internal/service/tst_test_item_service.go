package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/minio/minio-go/v7"
	"github.com/redis/go-redis/v9"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/emptypb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	hearingtestV1 "go-wind-admin/api/gen/go/hearingtest/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/devicefile"
	"go-wind-admin/app/admin/service/internal/data/ent/tsttestitem"

	"go-wind-admin/pkg/middleware/auth"
	"go-wind-admin/pkg/oss"
	"go-wind-admin/pkg/otoxml"
)

// tstOptionValuePattern 枚举选项 value 格式(PRD §5.1:字母数字下划线 1~50)。
var tstOptionValuePattern = regexp.MustCompile(`^[a-zA-Z0-9_]{1,50}$`)

// tstItemAnchorFields 条目引用态锚点字段(被组合引用后不可改;FieldMask 经 protojson 反序列化为 snake_case)。
var tstItemAnchorFields = map[string]struct{}{
	"name":       {},
	"data_type":  {},
	"side":       {},
	"unit":       {},
	"entry_mode": {},
}

// tstItemImmutableFields 条目恒不可变字段(Immutable 列)。
var tstItemImmutableFields = map[string]struct{}{
	"code":      {},
	"is_preset": {},
}

// tstXMLMappingMaxBytes 映射配置 JSON 上限(PRD §5.1)。
const tstXMLMappingMaxBytes = 8 * 1024

// TstTestItemService 测试条目 BFF 服务(TST-02/03)。
type TstTestItemService struct {
	// 嵌入 HTTP server 接口,覆写全部方法
	adminV1.TstTestItemServiceHTTPServer

	log            *log.Helper
	itemRepo       *data.TstTestItemRepo
	typeRepo       *data.TstTestTypeRepo // 所属类型存在/启用校验
	deviceFileRepo *data.DeviceFileRepo  // 预览 deviceFileId 通道(平台级资源)
	mc             *oss.MinIOClient      // 预览取设备文件原件
	rdb            *redis.Client         // 预览防刷限流
	guard          *writeGuard           // 写接口防刷/幂等(复用公共守卫)
}

// NewTstTestItemService 构造测试条目服务。
func NewTstTestItemService(ctx *bootstrap.Context, itemRepo *data.TstTestItemRepo, typeRepo *data.TstTestTypeRepo, deviceFileRepo *data.DeviceFileRepo, mc *oss.MinIOClient, rdb *redis.Client) *TstTestItemService {
	return &TstTestItemService{
		log:            ctx.NewLoggerHelper("tst/test-item/service/admin-service"),
		itemRepo:       itemRepo,
		typeRepo:       typeRepo,
		deviceFileRepo: deviceFileRepo,
		mc:             mc,
		rdb:            rdb,
		guard:          newWriteGuard(rdb),
	}
}

// validateItemName 条目名称必填且 ≤50 字符。
func validateItemName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || len([]rune(trimmed)) > 50 {
		return adminV1.ErrorBadRequest("条目名称必填且不超过50字符")
	}
	return nil
}

// validateItemNumberFields NUMBER 分支:范围/小数位合法,禁带枚举选项。
func validateItemNumberFields(d *hearingtestV1.TestItem) error {
	// min < max(同时提供时)且绝对值受限
	if d.ValueMin != nil && d.ValueMax != nil && d.GetValueMin() >= d.GetValueMax() {
		return adminV1.ErrorBadRequest("取值下限必须小于上限")
	}
	if (d.ValueMin != nil && (d.GetValueMin() < -1e6 || d.GetValueMin() > 1e6)) ||
		(d.ValueMax != nil && (d.GetValueMax() < -1e6 || d.GetValueMax() > 1e6)) {
		return adminV1.ErrorBadRequest("取值范围绝对值不得超过1e6")
	}
	// 小数位 0~2
	if d.Decimals != nil && d.GetDecimals() > 2 {
		return adminV1.ErrorBadRequest("小数位数仅允许0~2")
	}
	// NUMBER 不允许枚举选项
	if len(d.GetEnumOptions()) > 0 {
		return adminV1.ErrorBadRequest("仅ENUM类型允许配置枚举选项")
	}
	return nil
}

// validateItemEnumFields ENUM 分支:选项 2~20 项、label/value 格式、value 唯一,禁带单位/范围。
func validateItemEnumFields(d *hearingtestV1.TestItem) error {
	options := d.GetEnumOptions()
	// 选项数 2~20
	if len(options) < 2 || len(options) > 20 {
		return adminV1.ErrorBadRequest("ENUM类型必须配置2~20个枚举选项")
	}
	// 逐项校验(value 同条目唯一)
	seen := make(map[string]struct{}, len(options))
	for _, opt := range options {
		if err := validateItemOption(opt, seen); err != nil {
			return err
		}
	}
	// ENUM 不允许单位/范围
	if d.GetUnit() != "" || d.ValueMin != nil || d.ValueMax != nil {
		return adminV1.ErrorBadRequest("ENUM类型不允许配置单位与取值范围")
	}
	return nil
}

// validateItemOption 校验单个枚举选项:label 1~20 字符、value 格式且唯一。
func validateItemOption(opt *hearingtestV1.TestItemOption, seen map[string]struct{}) error {
	// label 必填 1~20 字符
	label := strings.TrimSpace(opt.GetLabel())
	if label == "" || len([]rune(label)) > 20 {
		return adminV1.ErrorBadRequest("选项文案必填且不超过20字符")
	}
	// value 格式(锚点,稳定字符集)
	val := opt.GetValue()
	if !tstOptionValuePattern.MatchString(val) {
		return adminV1.ErrorBadRequest("选项值格式非法(字母/数字/下划线,1~50位)")
	}
	// value 同条目唯一
	if _, ok := seen[val]; ok {
		return adminV1.ErrorBadRequest("选项值重复: %s", val)
	}
	seen[val] = struct{}{}
	return nil
}

// validateItemTextFields TEXT 分支:长度上限 1~2000,禁带单位/范围/选项。
func validateItemTextFields(d *hearingtestV1.TestItem) error {
	// 文本长度上限区间
	if d.TextMaxLen != nil && (d.GetTextMaxLen() < 1 || d.GetTextMaxLen() > 2000) {
		return adminV1.ErrorBadRequest("文本长度上限须在1~2000之间")
	}
	// TEXT 不允许单位/范围/选项
	if d.GetUnit() != "" || d.ValueMin != nil || d.ValueMax != nil || len(d.GetEnumOptions()) > 0 {
		return adminV1.ErrorBadRequest("TEXT类型不允许配置单位/取值范围/枚举选项")
	}
	return nil
}

// validateItemDataTypeBranch 按数据类型分支校验字段组合(PRD §5.1 校验矩阵)。
func validateItemDataTypeBranch(d *hearingtestV1.TestItem) error {
	switch d.GetDataType() {
	case hearingtestV1.DataType_NUMBER:
		return validateItemNumberFields(d)
	case hearingtestV1.DataType_ENUM:
		return validateItemEnumFields(d)
	case hearingtestV1.DataType_TEXT:
		return validateItemTextFields(d)
	default:
		return adminV1.ErrorBadRequest("data_type is required")
	}
}

// validateItemMappingPrecheck 映射配置预检:仅 DEVICE 允许、≤8KB、JSON 合法。
// 严格 schema 校验(PRD §4.3.1 规则 1~6)由映射校验器承接(任务 0008 接入)。
func validateItemMappingPrecheck(d *hearingtestV1.TestItem) error {
	mapping := strings.TrimSpace(d.GetXmlMapping())
	// 空映射恒放行(DEVICE 未配置=不回填)
	if mapping == "" {
		return nil
	}
	// 仅 DEVICE 允许携带映射(COMPUTED/MANUAL 均拒)
	if d.GetEntryMode() != hearingtestV1.EntryMode_DEVICE {
		return adminV1.ErrorBadRequest("仅DEVICE录入方式允许配置XML映射")
	}
	// 大小上限
	if len(mapping) > tstXMLMappingMaxBytes {
		return adminV1.ErrorBadRequest("映射配置超过8KB上限")
	}
	// JSON 合法性预检
	if !json.Valid([]byte(mapping)) {
		return adminV1.ErrorBadRequest("映射配置不是合法JSON")
	}
	return nil
}

// validateTestItem 创建/全量更新入口校验:名称/侧别/录入方式/分支矩阵/映射预检。
func validateTestItem(d *hearingtestV1.TestItem) error {
	// 名称
	if err := validateItemName(d.GetName()); err != nil {
		return err
	}
	// 侧别/录入方式不得未指定
	if d.GetSide() == hearingtestV1.Side_SIDE_UNSPECIFIED {
		return adminV1.ErrorBadRequest("side is required")
	}
	if d.GetEntryMode() == hearingtestV1.EntryMode_ENTRY_MODE_UNSPECIFIED {
		return adminV1.ErrorBadRequest("entry_mode is required")
	}
	// 数据类型分支矩阵
	if err := validateItemDataTypeBranch(d); err != nil {
		return err
	}
	// 映射预检
	return validateItemMappingPrecheck(d)
}

// List 分页查询条目列表(回填被组合引用数)。
func (s *TstTestItemService) List(ctx context.Context, req *paginationV1.PagingRequest) (*hearingtestV1.ListTestItemResponse, error) {
	s.log.Infof("【TST-TestItem-List】请求=%s", req.String())
	resp, err := s.itemRepo.List(ctx, req)
	if err != nil {
		return nil, err
	}
	// 批量回填被引用数(ref_combo_count 非 DB 列)
	if err := s.populateRefCounts(ctx, resp.GetItems()); err != nil {
		return nil, err
	}
	return resp, nil
}

// populateRefCounts 批量回填条目的被组合引用数(防 N+1)。
func (s *TstTestItemService) populateRefCounts(ctx context.Context, items []*hearingtestV1.TestItem) error {
	if len(items) == 0 {
		return nil
	}
	// 收集条目 ID
	ids := make([]uint32, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.GetId())
	}
	// 一次 GroupBy 聚合并回填
	countMap, err := s.itemRepo.CountRefByItemIDs(ctx, ids)
	if err != nil {
		return err
	}
	for _, it := range items {
		it.RefComboCount = trans.Ptr(countMap[it.GetId()])
	}
	return nil
}

// Get 查询条目详情(含映射配置全文与被引用数)。
func (s *TstTestItemService) Get(ctx context.Context, req *hearingtestV1.GetTestItemRequest) (*hearingtestV1.TestItemDetailResponse, error) {
	s.log.Infof("【TST-TestItem-Get】请求=%s", req.String())
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	dto, err := s.itemRepo.Get(ctx, req)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("测试条目不存在")
		}
		return nil, err
	}
	// 回填被引用数
	if dto != nil {
		countMap, err := s.itemRepo.CountRefByItemIDs(ctx, []uint32{req.GetId()})
		if err != nil {
			return nil, err
		}
		dto.RefComboCount = trans.Ptr(countMap[req.GetId()])
	}
	return &hearingtestV1.TestItemDetailResponse{Data: dto}, nil
}

// Create 创建条目:防刷/幂等 + 类型存在启用 + 分支矩阵 + code/name 唯一 + 写操作人。
func (s *TstTestItemService) Create(ctx context.Context, req *hearingtestV1.CreateTestItemRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【TST-TestItem-Create】请求=%s", req.String())
	// 入口校验
	if req == nil || req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 防刷限流 + 幂等去重(失败释放占位)
	repeat, dk, gErr := s.guard.before(ctx, "default", tenantKeyFromCtx(ctx), clientRequestIDFromContext(ctx))
	if gErr != nil {
		return nil, gErr
	}
	if repeat {
		return &emptypb.Empty{}, nil
	}
	defer func() {
		if err != nil {
			s.guard.release(ctx, dk)
		}
	}()
	// 取操作人
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, adminV1.ErrorUnauthorized("missing operator")
	}
	// 业务校验(类型/格式/唯一)
	if err = s.validateCreate(ctx, req.Data); err != nil {
		return nil, err
	}
	// 用户侧创建不允许自封预置(预置仅种子写入)
	req.Data.IsPreset = trans.Ptr(false)
	req.Data.CreatedBy = trans.Ptr(operator.UserId)
	if err = s.itemRepo.Create(ctx, req); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// validateCreate 创建前置校验:code 格式唯一、name 同类型唯一、类型存在且启用、分支矩阵。
func (s *TstTestItemService) validateCreate(ctx context.Context, d *hearingtestV1.TestItem) error {
	// code 格式
	if !tstCodePattern.MatchString(d.GetCode()) {
		return adminV1.ErrorBadRequest("条目编码格式非法(大写字母开头,大写字母/数字/下划线,2~50位)")
	}
	// 分支矩阵与映射预检
	if err := validateTestItem(d); err != nil {
		return err
	}
	// 所属类型存在且启用(PRD §4.1 停用语义:停用类型不可新建条目)
	if err := s.checkTypeUsable(ctx, d.GetTestTypeId()); err != nil {
		return err
	}
	// 映射严格 schema 校验(PRD §4.3.1 规则 1~5;空映射跳过)
	if _, err := validateMappingStrict(d.GetXmlMapping(), d.GetDataType(), d.GetSide()); err != nil {
		return err
	}
	// code 租户内唯一
	if dup, err := s.itemRepo.IsCodeExist(ctx, d.GetCode()); err != nil {
		return err
	} else if dup {
		return adminV1.ErrorConflict("条目编码已存在: %s", d.GetCode())
	}
	// name 同类型内唯一
	if dup, err := s.itemRepo.IsNameExistInType(ctx, d.GetTestTypeId(), strings.TrimSpace(d.GetName()), 0); err != nil {
		return err
	} else if dup {
		return adminV1.ErrorConflict("同类型下条目名称已存在: %s", d.GetName())
	}
	return nil
}

// checkTypeUsable 校验所属类型存在且启用。
func (s *TstTestItemService) checkTypeUsable(ctx context.Context, typeID uint32) error {
	if typeID == 0 {
		return adminV1.ErrorBadRequest("test_type_id is required")
	}
	entities, err := s.typeRepo.GetByIDs(ctx, []uint32{typeID})
	if err != nil {
		return err
	}
	// 不存在或已停用均拒(400,PRD §4.2 异常流)
	if len(entities) == 0 {
		return adminV1.ErrorBadRequest("所属测试类型不存在")
	}
	if entities[0].IsEnabled != nil && !*entities[0].IsEnabled {
		return adminV1.ErrorBadRequest("所属测试类型已停用,不可新建条目")
	}
	return nil
}

// Update 更新条目:防刷/幂等 + 引用态守卫(FOR UPDATE + value 集合比对)+ 预置守卫。
func (s *TstTestItemService) Update(ctx context.Context, req *hearingtestV1.UpdateTestItemRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【TST-TestItem-Update】请求=%s", req.String())
	// 入口校验
	if req == nil || req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("id is required")
	}
	// 防刷限流 + 幂等去重
	repeat, dk, gErr := s.guard.before(ctx, "default", tenantKeyFromCtx(ctx), clientRequestIDFromContext(ctx))
	if gErr != nil {
		return nil, gErr
	}
	if repeat {
		return &emptypb.Empty{}, nil
	}
	defer func() {
		if err != nil {
			s.guard.release(ctx, dk)
		}
	}()
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, adminV1.ErrorUnauthorized("missing operator")
	}
	// 局部字段级校验(仅校验携带的字段)
	if err = s.validateUpdateFields(ctx, req); err != nil {
		return nil, err
	}
	// 写操作人与 ID
	req.Data.Id = trans.Ptr(req.GetId())
	req.Data.UpdatedBy = trans.Ptr(operator.UserId)
	if req.UpdateMask != nil {
		req.UpdateMask.Paths = append(req.UpdateMask.Paths, "updated_by")
	}
	// 事务内守卫 + 更新(关闭 TOCTOU)
	err = data.WithTx(ctx, s.itemRepo.Client(), func(tx *ent.Tx) error {
		return s.guardedUpdateInTx(ctx, tx, req)
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// validateUpdateFields 更新字段级校验:名称格式/映射预检/新类型可用性(仅对携带字段)。
func (s *TstTestItemService) validateUpdateFields(ctx context.Context, req *hearingtestV1.UpdateTestItemRequest) error {
	d := req.Data
	// 名称格式(携带时)
	if d.Name != nil {
		if err := validateItemName(d.GetName()); err != nil {
			return err
		}
	}
	// 映射预检(携带时;entry_mode 一致性在守卫后按当前实体判定,此处仅做格式面)
	if d.XmlMapping != nil && strings.TrimSpace(d.GetXmlMapping()) != "" {
		if len(d.GetXmlMapping()) > tstXMLMappingMaxBytes {
			return adminV1.ErrorBadRequest("映射配置超过8KB上限")
		}
		if !json.Valid([]byte(d.GetXmlMapping())) {
			return adminV1.ErrorBadRequest("映射配置不是合法JSON")
		}
	}
	// 变更所属类型时校验新类型可用
	if d.TestTypeId != nil {
		if err := s.checkTypeUsable(ctx, d.GetTestTypeId()); err != nil {
			return err
		}
	}
	return nil
}

// guardedUpdateInTx 事务内守卫判定与更新:Immutable/锚点字段/选项 value 集合/预置守卫。
func (s *TstTestItemService) guardedUpdateInTx(ctx context.Context, tx *ent.Tx, req *hearingtestV1.UpdateTestItemRequest) error {
	// 锁条目行
	current, err := s.itemRepo.GetOneForUpdate(ctx, tx, req.GetId())
	if err != nil {
		if ent.IsNotFound(err) {
			return adminV1.ErrorNotFound("测试条目不存在")
		}
		return adminV1.ErrorInternalServerError("lock test item failed")
	}
	paths := req.GetUpdateMask().GetPaths()
	// Immutable 字段(code/is_preset)入 mask 即拒
	if maskTouchesFields(paths, tstItemImmutableFields) {
		return adminV1.ErrorConflict("条目编码建后不可修改")
	}
	// 守卫判定(引用态 + 预置)
	if err := s.applyAnchorGuards(ctx, req, current, paths); err != nil {
		return err
	}
	// 有效值合并后的映射复验(改 side/data_type/entry_mode/映射任一都须整体自洽)
	if err := s.validateEffectiveMapping(req, current); err != nil {
		return err
	}
	// 名称变更时同类型唯一(排除自身;类型可能同时变更,取目标类型)
	if req.Data.Name != nil {
		targetType := current.TestTypeID
		if req.Data.TestTypeId != nil {
			targetType = req.Data.GetTestTypeId()
		}
		if dup, err := s.itemRepo.IsNameExistInType(ctx, targetType, strings.TrimSpace(req.Data.GetName()), req.GetId()); err != nil {
			return err
		} else if dup {
			return adminV1.ErrorConflict("同类型下条目名称已存在: %s", req.Data.GetName())
		}
	}
	// 放行更新(事务内)
	return s.itemRepo.UpdateWithTx(ctx, tx, req)
}

// applyAnchorGuards 引用态锚点守卫 + 预置身份守卫 + 选项 value 集合比对。
func (s *TstTestItemService) applyAnchorGuards(ctx context.Context, req *hearingtestV1.UpdateTestItemRequest, current *ent.TstTestItem, paths []string) error {
	// 预置条目:身份字段(锚点集合)恒不可改,与是否被引用无关
	if current.IsPreset && (req.UpdateMask == nil || maskTouchesFields(paths, tstItemAnchorFields)) {
		return adminV1.ErrorConflict("预置条目身份字段(名称/类型/侧别/单位/录入方式)不可修改")
	}
	// 引用反查(单次 IN)
	refMap, err := s.itemRepo.RefComboIDsByItemIDs(ctx, []uint32{req.GetId()})
	if err != nil {
		return err
	}
	comboIDs := refMap[req.GetId()]
	if len(comboIDs) == 0 {
		return nil
	}
	// 被引用:mask 缺失(全量更新)或触碰锚点 → 拒
	if req.UpdateMask == nil || maskTouchesFields(paths, tstItemAnchorFields) {
		return adminV1.ErrorConflict("条目已被组合引用,锚点字段(名称/数据类型/侧别/单位/录入方式)不可修改,引用组合: %s", formatUintSlice(comboIDs))
	}
	// 被引用且改选项:value 集合必须不变(仅 label/顺序可改)
	if maskTouchesFields(paths, map[string]struct{}{"enum_options": {}}) {
		if !sameOptionValueSet(current.EnumOptions, req.Data.GetEnumOptions()) {
			return adminV1.ErrorConflict("条目已被组合引用,枚举选项value集合不可变(仅可改文案),引用组合: %s", formatUintSlice(comboIDs))
		}
	}
	return nil
}

// validateEffectiveMapping 更新后的有效映射自洽校验:incoming 与 current 合并出生效值再验。
// 覆盖场景:仅改映射/仅改 side 或 data_type(存量映射须仍匹配)/改 entry_mode 为非 DEVICE(须同时清空映射)。
func (s *TstTestItemService) validateEffectiveMapping(req *hearingtestV1.UpdateTestItemRequest, current *ent.TstTestItem) error {
	d := req.Data
	// 有效映射(incoming 优先;显式空串=清空)
	mapping := ""
	if current.XMLMapping != nil {
		mapping = *current.XMLMapping
	}
	if d.XmlMapping != nil {
		mapping = d.GetXmlMapping()
	}
	if strings.TrimSpace(mapping) == "" {
		return nil
	}
	// 有效录入方式:非 DEVICE 且映射非空 → 400(须同时清空映射)
	entryMode := hearingtestV1.EntryMode(hearingtestV1.EntryMode_value[string(current.EntryMode)])
	if d.EntryMode != nil {
		entryMode = d.GetEntryMode()
	}
	if entryMode != hearingtestV1.EntryMode_DEVICE {
		return adminV1.ErrorBadRequest("录入方式改为非DEVICE时必须同时清空XML映射")
	}
	// 有效数据类型/侧别
	dataType := hearingtestV1.DataType(hearingtestV1.DataType_value[string(current.DataType)])
	if d.DataType != nil {
		dataType = d.GetDataType()
	}
	side := hearingtestV1.Side(hearingtestV1.Side_value[string(current.Side)])
	if d.Side != nil {
		side = d.GetSide()
	}
	// 严格 schema 复验
	_, err := validateMappingStrict(mapping, dataType, side)
	return err
}

// sameOptionValueSet 比对新旧枚举选项的 value 集合是否完全一致。
func sameOptionValueSet(oldOpts, newOpts []*hearingtestV1.TestItemOption) bool {
	if len(oldOpts) != len(newOpts) {
		return false
	}
	// 旧集合建索引
	oldSet := make(map[string]struct{}, len(oldOpts))
	for _, o := range oldOpts {
		oldSet[o.GetValue()] = struct{}{}
	}
	// 新集合逐一命中(长度相等+全命中=集合一致)
	for _, n := range newOpts {
		if _, ok := oldSet[n.GetValue()]; !ok {
			return false
		}
	}
	return true
}

// 预览通道文件大小上限(PRD §4.3.2:fileUrl 通道 5MB / deviceFileId 通道 50MB)。
const (
	tstPreviewURLMaxBytes    = 5 * 1024 * 1024
	tstPreviewDeviceMaxBytes = 50 * 1024 * 1024
	tstPreviewTimeout        = 30 * time.Second
	tstPreviewMaxItems       = 100
)

// tstPreviewHTTPClient 预览拉取样例文件的 HTTP 客户端:
// 显式绕过系统代理(本机代理会劫持 MinIO 主机名请求)+ 20s 超时。
var tstPreviewHTTPClient = &http.Client{
	Timeout:   20 * time.Second,
	Transport: &http.Transport{Proxy: nil},
}

// PreviewMapping 映射预览(TST-03 验收核心):双通道取样例 → otoxml 全流程解析 → 逐条目取数。
// 纯内存操作:不落库、不回填、不产生业务审计(仅入口日志);防刷 10 次/分钟。
func (s *TstTestItemService) PreviewMapping(ctx context.Context, req *hearingtestV1.PreviewMappingRequest) (*hearingtestV1.PreviewMappingResponse, error) {
	s.log.Infof("【TST-TestItem-PreviewMapping】请求=%s", req.String())
	// 入口校验:样例来源二选一 + itemIds 1~100
	if req == nil || req.Sample == nil {
		return nil, adminV1.ErrorBadRequest("sample(fileUrl/deviceFileId二选一)必填")
	}
	if len(req.GetItemIds()) == 0 || len(req.GetItemIds()) > tstPreviewMaxItems {
		return nil, adminV1.ErrorBadRequest("itemIds须为1~100个")
	}
	// 防刷限流(10 次/分钟/租户;Redis 异常 fail-open,只读无数据风险)
	if err := applyRateLimit(ctx, s.rdb, "tst.preview", tenantKeyFromCtx(ctx)); err != nil {
		return nil, err
	}
	// 整体超时(50MB 设备文件全解析上限,PRD §5.8)
	ctx, cancel := context.WithTimeout(ctx, tstPreviewTimeout)
	defer cancel()
	// 取样例文件字节
	fileData, err := s.fetchPreviewSample(ctx, req.GetSample())
	if err != nil {
		return nil, err
	}
	// 内容嗅探 + Session 解析(非法 XML 返回可读 400,不报 500)
	if !otoxml.IsProbablyXML(fileData) {
		return nil, adminV1.ErrorBadRequest("样例文件不是XML内容")
	}
	sess, err := otoxml.ParseSession(fileData)
	if err != nil {
		return nil, adminV1.ErrorBadRequest("样例文件解析失败(非法XML或协议不符): %s", err.Error())
	}
	// 逐条目取数并组装响应
	return s.buildPreviewResponse(ctx, sess, req.GetItemIds())
}

// fetchPreviewSample 双通道取样例:fileUrl HTTP 拉取(≤5MB)/deviceFileId MinIO 原件(≤50MB)。
func (s *TstTestItemService) fetchPreviewSample(ctx context.Context, sample *hearingtestV1.PreviewSample) ([]byte, error) {
	switch src := sample.Source.(type) {
	case *hearingtestV1.PreviewSample_FileUrl:
		return s.fetchSampleByURL(ctx, src.FileUrl)
	case *hearingtestV1.PreviewSample_DeviceFileId:
		return s.fetchSampleByDeviceFile(ctx, src.DeviceFileId)
	default:
		return nil, adminV1.ErrorBadRequest("sample(fileUrl/deviceFileId二选一)必填")
	}
}

// fetchSampleByURL 经文件上传通道下载地址拉取样例(BR-08 人工 XML ≤5MB)。
func (s *TstTestItemService) fetchSampleByURL(ctx context.Context, fileURL string) ([]byte, error) {
	if strings.TrimSpace(fileURL) == "" {
		return nil, adminV1.ErrorBadRequest("fileUrl不能为空")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL, nil)
	if err != nil {
		return nil, adminV1.ErrorBadRequest("fileUrl非法: %s", err.Error())
	}
	// 三方调用日志(GLOBAL.md)
	s.log.Infof("【TST-映射预览】调用远程接口-拉取样例文件, 请求=%s", fileURL)
	resp, err := tstPreviewHTTPClient.Do(httpReq)
	if err != nil {
		s.log.Errorf("fetch preview sample failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("样例文件拉取失败(文件过大或地址不可达)")
	}
	defer resp.Body.Close()
	s.log.Infof("【TST-映射预览】调用远程接口-拉取样例文件, 响应=HTTP %d", resp.StatusCode)
	// 私有读桶直链 401/403:回退为对象存储客户端按 bucket/key 直读(与上传通道同源凭证)
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
		return s.fetchSampleViaOSSClient(ctx, fileURL)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, adminV1.ErrorBadRequest("样例文件拉取失败: HTTP %d", resp.StatusCode)
	}
	// 上限 5MB(读到上限+1 字节即判超限)
	fileData, err := io.ReadAll(io.LimitReader(resp.Body, tstPreviewURLMaxBytes+1))
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("样例文件读取失败")
	}
	if len(fileData) > tstPreviewURLMaxBytes {
		return nil, adminV1.ErrorBadRequest("样例文件超过5MB上限")
	}
	return fileData, nil
}

// fetchSampleViaOSSClient 私有读桶回退:从 URL 解析 bucket/key 后经对象存储客户端直读。
// 兼容两种 URL 形态:虚拟主机式(bucket.endpoint/key,阿里云 OSS)与路径式(endpoint/bucket/key,MinIO)。
func (s *TstTestItemService) fetchSampleViaOSSClient(ctx context.Context, fileURL string) ([]byte, error) {
	bucket, key, err := parseOSSObjectURL(fileURL)
	if err != nil {
		return nil, adminV1.ErrorBadRequest("样例文件拉取失败(私有桶直链不可读且URL无法解析对象): %s", err.Error())
	}
	obj, err := s.mc.GetClient().GetObject(ctx, bucket, key, minio.GetObjectOptions{})
	if err != nil {
		s.log.Errorf("get sample object failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("样例文件读取失败")
	}
	defer obj.Close()
	fileData, err := io.ReadAll(io.LimitReader(obj, tstPreviewURLMaxBytes+1))
	if err != nil {
		s.log.Errorf("read sample object failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("样例文件读取失败")
	}
	if len(fileData) > tstPreviewURLMaxBytes {
		return nil, adminV1.ErrorBadRequest("样例文件超过5MB上限")
	}
	return fileData, nil
}

// parseOSSObjectURL 从对象 URL 解析 bucket/key(虚拟主机式取主机首段,路径式取路径首段)。
func parseOSSObjectURL(fileURL string) (bucket, key string, err error) {
	u, err := url.Parse(fileURL)
	if err != nil {
		return "", "", err
	}
	path := strings.TrimPrefix(u.Path, "/")
	hostLabels := strings.Split(u.Hostname(), ".")
	// 虚拟主机式:bucket.oss-region.aliyuncs.com/key(主机 ≥3 段且路径不含 bucket)
	if len(hostLabels) >= 3 && path != "" {
		return hostLabels[0], path, nil
	}
	// 路径式:endpoint/bucket/key
	segs := strings.SplitN(path, "/", 2)
	if len(segs) == 2 && segs[0] != "" && segs[1] != "" {
		return segs[0], segs[1], nil
	}
	return "", "", fmt.Errorf("无法从URL解析bucket/key")
}

// fetchSampleByDeviceFile 取已采集设备文件原件(平台级资源仅做存在性校验,PRD §4.3.2)。
func (s *TstTestItemService) fetchSampleByDeviceFile(ctx context.Context, deviceFileID uint32) ([]byte, error) {
	if deviceFileID == 0 {
		return nil, adminV1.ErrorBadRequest("deviceFileId不能为0")
	}
	// 存在性预查(DEV 仓储 GetEnt 将 NotFound 归并为 500,此处先行区分出 404)
	exist, err := s.itemRepo.Client().DeviceFile.Query().
		Where(devicefile.IDEQ(deviceFileID)).
		Exist(ctx)
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("查询设备文件失败")
	}
	if !exist {
		return nil, adminV1.ErrorNotFound("设备文件不存在")
	}
	f, err := s.deviceFileRepo.GetEnt(ctx, deviceFileID)
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("查询设备文件失败")
	}
	// 从 MinIO 取回原始字节(≤50MB,BR-08 设备通道上限)
	obj, err := s.mc.GetClient().GetObject(ctx, f.StorageBucket, f.StorageKey, minio.GetObjectOptions{})
	if err != nil {
		s.log.Errorf("get device file object failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("读取设备文件失败")
	}
	defer obj.Close()
	fileData, err := io.ReadAll(io.LimitReader(obj, tstPreviewDeviceMaxBytes+1))
	if err != nil {
		s.log.Errorf("read device file object failed: %s", err.Error())
		return nil, adminV1.ErrorInternalServerError("读取设备文件失败")
	}
	if len(fileData) > tstPreviewDeviceMaxBytes {
		return nil, adminV1.ErrorBadRequest("设备文件超过50MB上限")
	}
	return fileData, nil
}

// buildPreviewResponse 逐条目解析映射并取数,组装结果与文件摘要。
func (s *TstTestItemService) buildPreviewResponse(ctx context.Context, sess *otoxml.Session, itemIDs []uint32) (*hearingtestV1.PreviewMappingResponse, error) {
	// 批量取条目(TenantPrivacy 自动租户过滤)
	entities, err := s.itemRepo.GetByIDs(ctx, itemIDs)
	if err != nil {
		return nil, err
	}
	entityByID := make(map[uint32]*ent.TstTestItem, len(entities))
	for _, e := range entities {
		entityByID[e.ID] = e
	}
	// 组装映射集(存量映射复用严格校验器解析;非法/缺失记入结果)
	mappings := make(map[uint32]*otoxml.ItemMapping, len(itemIDs))
	preErr := make(map[uint32]string, 4)
	for _, id := range itemIDs {
		s.collectItemMapping(id, entityByID[id], mappings, preErr)
	}
	// 取数(纯内存)
	evalResults := otoxml.Evaluate(sess.Actions, mappings)
	return assemblePreviewResponse(sess, itemIDs, entityByID, evalResults, preErr), nil
}

// collectItemMapping 单条目映射收集:不存在/未配置/解析失败记入 preErr,合法映射入集。
func (s *TstTestItemService) collectItemMapping(id uint32, entity *ent.TstTestItem, mappings map[uint32]*otoxml.ItemMapping, preErr map[uint32]string) {
	if entity == nil {
		preErr[id] = "条目不存在(或无权访问)"
		return
	}
	raw := ""
	if entity.XMLMapping != nil {
		raw = *entity.XMLMapping
	}
	if strings.TrimSpace(raw) == "" {
		preErr[id] = "条目未配置XML映射"
		return
	}
	dataType := hearingtestV1.DataType(hearingtestV1.DataType_value[string(entity.DataType)])
	side := hearingtestV1.Side(hearingtestV1.Side_value[string(entity.Side)])
	m, err := validateMappingStrict(raw, dataType, side)
	if err != nil {
		preErr[id] = "存量映射配置非法: " + err.Error()
		return
	}
	mappings[id] = m
}

// assemblePreviewResponse 组装逐条目结果与文件摘要(命名空间去重)。
func assemblePreviewResponse(sess *otoxml.Session, itemIDs []uint32, entityByID map[uint32]*ent.TstTestItem, evalResults map[uint32]*otoxml.EvalResult, preErr map[uint32]string) *hearingtestV1.PreviewMappingResponse {
	results := make([]*hearingtestV1.MappingPreviewResult, 0, len(itemIDs))
	for _, id := range itemIDs {
		r := &hearingtestV1.MappingPreviewResult{ItemId: trans.Ptr(id), Hit: trans.Ptr(false)}
		if e := entityByID[id]; e != nil {
			r.ItemCode = trans.Ptr(e.Code)
			r.Unit = trans.Ptr(e.Unit)
		}
		// 前置错误(不存在/未配置/映射非法)优先
		if msg, ok := preErr[id]; ok {
			r.Error = trans.Ptr(msg)
			results = append(results, r)
			continue
		}
		// 取数结果映射
		if ev := evalResults[id]; ev != nil {
			r.Hit = trans.Ptr(ev.Hit)
			r.Value = trans.Ptr(ev.Value)
			r.MatchedPath = trans.Ptr(ev.MatchedPath)
			r.Error = trans.Ptr(ev.Err)
			if ev.SourceAction != nil {
				r.SourceAction = &hearingtestV1.SourceActionRef{
					DataType:   trans.Ptr(ev.SourceAction.DataType),
					Namespace:  trans.Ptr(ev.SourceAction.Namespace),
					ActionTime: trans.Ptr(ev.SourceAction.ActionTime),
				}
			}
		}
		results = append(results, r)
	}
	// 文件摘要:Action 数 + 去重命名空间
	nsSeen := make(map[string]struct{}, 4)
	namespaces := make([]string, 0, 4)
	for _, a := range sess.Actions {
		if _, ok := nsSeen[a.Namespace]; ok || a.Namespace == "" {
			continue
		}
		nsSeen[a.Namespace] = struct{}{}
		namespaces = append(namespaces, a.Namespace)
	}
	return &hearingtestV1.PreviewMappingResponse{
		Results: results,
		FileSummary: &hearingtestV1.PreviewFileSummary{
			ActionCount: trans.Ptr(uint32(len(sess.Actions))),
			Namespaces:  namespaces,
		},
	}
}

// Delete 批量删除条目:单事务 + FOR UPDATE + 预置/被引用整批拒(附 itemId→comboIds 明细)。
func (s *TstTestItemService) Delete(ctx context.Context, req *hearingtestV1.DeleteTestItemRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【TST-TestItem-Delete】请求=%s", req.String())
	if req == nil || len(req.GetIds()) == 0 {
		return nil, adminV1.ErrorBadRequest("ids required")
	}
	// 防刷限流 + 幂等去重
	repeat, dk, gErr := s.guard.before(ctx, "default", tenantKeyFromCtx(ctx), clientRequestIDFromContext(ctx))
	if gErr != nil {
		return nil, gErr
	}
	if repeat {
		return &emptypb.Empty{}, nil
	}
	defer func() {
		if err != nil {
			s.guard.release(ctx, dk)
		}
	}()
	// 原子批量:事务内锁行 + 批量守卫(禁部分成功)
	err = data.WithTx(ctx, s.itemRepo.Client(), func(tx *ent.Tx) error {
		return s.guardedBatchDeleteInTx(ctx, tx, req.GetIds())
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// guardedBatchDeleteInTx 事务内批量删除守卫:锁行 → 预置拒 → 引用整批拒(附明细)→ 删除。
func (s *TstTestItemService) guardedBatchDeleteInTx(ctx context.Context, tx *ent.Tx, ids []uint32) error {
	// 锁所涉条目行(关闭"检查后新增挂载"的 TOCTOU)
	rows, err := tx.TstTestItem.Query().Where(tsttestitem.IDIn(ids...)).ForUpdate().All(ctx)
	if err != nil {
		return adminV1.ErrorInternalServerError("lock test items failed")
	}
	// 任一预置 → 整批拒
	for _, row := range rows {
		if row.IsPreset {
			return adminV1.ErrorConflict("预置条目不可删除: %s", row.Name)
		}
	}
	// 批量引用反查(一次 IN,任一被引用整批拒并附明细)
	refMap, err := s.itemRepo.RefComboIDsByItemIDs(ctx, ids)
	if err != nil {
		return err
	}
	if len(refMap) > 0 {
		var sb strings.Builder
		sb.WriteString("条目已被组合引用,整批拒绝删除: ")
		first := true
		// 拼接 itemId→comboIds 明细
		for iid, cids := range refMap {
			if !first {
				sb.WriteString("; ")
			}
			sb.WriteString("item=" + strconv.FormatUint(uint64(iid), 10) + " combos=[" + formatUintSlice(cids) + "]")
			first = false
		}
		return adminV1.ErrorConflict("%s", sb.String())
	}
	// 全部通过 → 事务内删除
	return s.itemRepo.BatchDeleteWithTx(ctx, tx, ids)
}
