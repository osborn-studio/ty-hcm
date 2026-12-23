package service

import (
	"context"
	"strings"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/redis/go-redis/v9"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/types/known/emptypb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	hearingtestV1 "go-wind-admin/api/gen/go/hearingtest/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/tsttestcombo"

	"go-wind-admin/pkg/middleware/auth"
)

// tstComboImmutableFields 组合恒不可经用户更新路径写入的字段(TSM-05/生命周期字段)。
var tstComboImmutableFields = map[string]struct{}{
	"is_template":    {},
	"status":         {},
	"source_type":    {},
	"source_id":      {},
	"is_preset":      {},
	"struct_version": {},
	"lock_version":   {},
	"published_at":   {},
	"published_by":   {},
	"locked_at":      {},
}

// tstComboMaxItems 组合条目数上限(PRD §5.1)。
const tstComboMaxItems = 200

// TstTestComboService 测试组合 BFF 服务(TST-05~TST-11)。
type TstTestComboService struct {
	// 嵌入 HTTP server 接口,覆写全部方法
	adminV1.TstTestComboServiceHTTPServer

	log           *log.Helper
	comboRepo     *data.TstTestComboRepo
	comboItemRepo *data.TstTestComboItemRepo
	itemRepo      *data.TstTestItemRepo // 条目存在/启用校验与详情组装
	typeRepo      *data.TstTestTypeRepo // 类型启用校验与分组名组装
	actDatEnabled bool                  // ACT/DAT 上线开关(CT-06,构造期注入)
	breaker       *circuitBreaker       // 跨表查询熔断器(公共组件,与 QUE 各自实例化)
	guard         *writeGuard           // 写接口防刷/幂等
}

// NewTstTestComboService 构造测试组合服务(构造期执行预置数据种子,幂等 only-insert)。
func NewTstTestComboService(ctx *bootstrap.Context, comboRepo *data.TstTestComboRepo, comboItemRepo *data.TstTestComboItemRepo, itemRepo *data.TstTestItemRepo, typeRepo *data.TstTestTypeRepo, rdb *redis.Client) *TstTestComboService {
	svc := &TstTestComboService{
		log:           ctx.NewLoggerHelper("tst/test-combo/service/admin-service"),
		comboRepo:     comboRepo,
		comboItemRepo: comboItemRepo,
		itemRepo:      itemRepo,
		typeRepo:      typeRepo,
		actDatEnabled: ProvideActDatEnabled(),
		breaker:       newCircuitBreaker(30, 10, 60),
		guard:         newWriteGuard(rdb),
	}
	// 预置数据种子(PRD §5.7;失败仅告警不阻断启动,下次重启重试)
	seedTstPresets(ctx.Context(), svc.log, typeRepo, itemRepo, comboRepo, comboItemRepo)
	return svc
}

// isUsed D-06 权威判定:被活动引用且已产生检测数据(降级链:开关关闭/熔断 OPEN → false 可编辑)。
func (s *TstTestComboService) isUsed(ctx context.Context, comboID uint32) (bool, error) {
	// ACT/DAT 未上线:降级 false(可编辑/可撤回/可删除,PRD §5.6)
	if !s.actDatEnabled {
		return false, nil
	}
	// 熔断 OPEN:降级 false + 告警
	if s.breaker.allowDegraded() {
		s.log.Warnf("ACT/DAT 跨表查询熔断降级 isUsed=false: combo=%d", comboID)
		return false, nil
	}
	used, err := s.comboRepo.ExistsUsed(ctx, comboID)
	if err != nil {
		// 跨表查询失败计入熔断并降级
		s.breaker.recordFailure()
		s.log.Warnf("ACT/DAT 跨表查询失败,降级 isUsed=false: %s", err.Error())
		return false, nil
	}
	s.breaker.recordSuccess()
	return used, nil
}

// activityRefCount 组合被活动引用数(删除守卫/编辑二次确认;降级恒 0)。
func (s *TstTestComboService) activityRefCount(ctx context.Context, comboID uint32) uint32 {
	if !s.actDatEnabled || s.breaker.allowDegraded() {
		return 0
	}
	n, err := s.comboRepo.CountActivityRefs(ctx, comboID)
	if err != nil {
		s.breaker.recordFailure()
		return 0
	}
	s.breaker.recordSuccess()
	return n
}

// List 分页查询组合列表(is_template/status/name 过滤经 PagingRequest query)。
func (s *TstTestComboService) List(ctx context.Context, req *paginationV1.PagingRequest) (*hearingtestV1.ListTestComboResponse, error) {
	s.log.Infof("【TST-TestCombo-List】请求=%s", req.String())
	return s.comboRepo.List(ctx, req)
}

// Get 查询组合详情(含条目挂载与类型分组信息,按 sort_order 升序,D-6 运行期组装)。
func (s *TstTestComboService) Get(ctx context.Context, req *hearingtestV1.GetTestComboRequest) (*hearingtestV1.TestComboDetailResponse, error) {
	s.log.Infof("【TST-TestCombo-Get】请求=%s", req.String())
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	dto, err := s.comboRepo.Get(ctx, req)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("测试组合不存在")
		}
		return nil, err
	}
	// 组装条目明细(挂载行 → 条目全量 → 类型名,两次 IN 查询防 N+1)
	items, err := s.assembleComboItems(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	return &hearingtestV1.TestComboDetailResponse{Data: dto, Items: items}, nil
}

// assembleComboItems 组装挂载明细:条目全量信息 + 所属类型名(前端按类型自然分组)。
func (s *TstTestComboService) assembleComboItems(ctx context.Context, comboID uint32) ([]*hearingtestV1.TestComboItemDetail, error) {
	rows, err := s.comboItemRepo.ListByComboID(ctx, comboID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	// 批量取条目实体
	itemIDs := make([]uint32, 0, len(rows))
	for _, row := range rows {
		itemIDs = append(itemIDs, row.TestItemID)
	}
	entities, err := s.itemRepo.GetByIDs(ctx, itemIDs)
	if err != nil {
		return nil, err
	}
	itemByID := make(map[uint32]*ent.TstTestItem, len(entities))
	typeIDSet := make(map[uint32]struct{}, 4)
	for _, e := range entities {
		itemByID[e.ID] = e
		typeIDSet[e.TestTypeID] = struct{}{}
	}
	// 批量取类型名
	typeNames, err := s.typeNamesByIDs(ctx, typeIDSet)
	if err != nil {
		return nil, err
	}
	// 逐挂载行组装(sort_order 已升序)
	details := make([]*hearingtestV1.TestComboItemDetail, 0, len(rows))
	for _, row := range rows {
		d := &hearingtestV1.TestComboItemDetail{
			Id:         trans.Ptr(row.ID),
			TestItemId: trans.Ptr(row.TestItemID),
		}
		if row.SortOrder != nil {
			d.SortOrder = trans.Ptr(*row.SortOrder)
		}
		if e := itemByID[row.TestItemID]; e != nil {
			d.Item = s.itemRepo.ToDTO(e)
			d.TestTypeName = trans.Ptr(typeNames[e.TestTypeID])
		}
		details = append(details, d)
	}
	return details, nil
}

// typeNamesByIDs 批量取类型名映射(一次 IN 查询)。
func (s *TstTestComboService) typeNamesByIDs(ctx context.Context, idSet map[uint32]struct{}) (map[uint32]string, error) {
	ids := make([]uint32, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	types, err := s.typeRepo.GetByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	names := make(map[uint32]string, len(types))
	for _, t := range types {
		names[t.ID] = t.Name
	}
	return names, nil
}

// Create 创建组合(TST-05):名称校验+命名空间唯一,生命周期字段强制初值。
func (s *TstTestComboService) Create(ctx context.Context, req *hearingtestV1.CreateTestComboRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【TST-TestCombo-Create】请求=%s", req.String())
	if req == nil || req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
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
	// 名称校验 + 命名空间唯一(DB 唯一索引兜底)
	name := strings.TrimSpace(req.Data.GetName())
	if name == "" || len([]rune(name)) > 50 {
		return nil, adminV1.ErrorBadRequest("组合名称必填且不超过50字符")
	}
	if dup, err := s.comboRepo.IsNameExist(ctx, name, req.Data.GetIsTemplate(), 0); err != nil {
		return nil, err
	} else if dup {
		return nil, adminV1.ErrorConflict("组合名称已存在: %s", name)
	}
	// 生命周期字段强制初值(用户侧不可指定,TSM-05)
	req.Data.Status = trans.Ptr(hearingtestV1.TestComboStatus_DRAFT)
	req.Data.SourceType = trans.Ptr(hearingtestV1.ComboSourceType_NEW)
	req.Data.SourceId = nil
	req.Data.StructVersion = trans.Ptr(uint32(1))
	req.Data.LockVersion = trans.Ptr(uint32(0))
	req.Data.IsPreset = trans.Ptr(false)
	req.Data.CreatedBy = trans.Ptr(operator.UserId)
	if err = s.comboRepo.Create(ctx, req); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// Update 元信息编辑(TST-09):FOR UPDATE → 锁定/预置守卫 → 乐观锁比对 → 更新 bump。
func (s *TstTestComboService) Update(ctx context.Context, req *hearingtestV1.UpdateTestComboRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【TST-TestCombo-Update】请求=%s", req.String())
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
	// 生命周期字段禁经用户更新路径写入
	if maskTouchesFields(req.GetUpdateMask().GetPaths(), tstComboImmutableFields) {
		return nil, adminV1.ErrorConflict("组合生命周期字段不可直接修改")
	}
	// 名称格式(携带时)
	if req.Data.Name != nil {
		name := strings.TrimSpace(req.Data.GetName())
		if name == "" || len([]rune(name)) > 50 {
			return nil, adminV1.ErrorBadRequest("组合名称必填且不超过50字符")
		}
	}
	req.Data.Id = trans.Ptr(req.GetId())
	req.Data.UpdatedBy = trans.Ptr(operator.UserId)
	if req.UpdateMask != nil {
		req.UpdateMask.Paths = append(req.UpdateMask.Paths, "updated_by")
	}
	// 事务内守卫 + 乐观锁 + 更新
	err = data.WithTx(ctx, s.comboRepo.Client(), func(tx *ent.Tx) error {
		return s.guardedMetaUpdateInTx(ctx, tx, req)
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// guardedMetaUpdateInTx 事务内元信息更新:锁行→LOCKED/预置守卫→乐观锁比对→名称唯一→更新。
func (s *TstTestComboService) guardedMetaUpdateInTx(ctx context.Context, tx *ent.Tx, req *hearingtestV1.UpdateTestComboRequest) error {
	current, err := s.comboRepo.GetOneForUpdate(ctx, tx, req.GetId())
	if err != nil {
		if ent.IsNotFound(err) {
			return adminV1.ErrorNotFound("测试组合不存在")
		}
		return adminV1.ErrorInternalServerError("lock test combo failed")
	}
	// 锁定守卫(LOCKED 终态,TSM-04;status 由 MarkUsed 单向写入即事实)
	if current.Status == tsttestcombo.StatusLocked {
		return adminV1.ErrorConflict("组合已使用锁定,不可编辑(可复制后修正)")
	}
	// 预置模板守卫
	if current.IsPreset {
		return adminV1.ErrorConflict("预置模板不可编辑(可复制)")
	}
	// 乐观锁比对(BR-06:提交须回传 data.lockVersion)
	if req.Data.LockVersion == nil || req.Data.GetLockVersion() != current.LockVersion {
		return adminV1.ErrorConflict("数据已被他人修改,请刷新后重试")
	}
	// 名称变更时命名空间唯一(排除自身)
	if req.Data.Name != nil {
		if dup, err := s.comboRepo.IsNameExist(ctx, strings.TrimSpace(req.Data.GetName()), current.IsTemplate, req.GetId()); err != nil {
			return err
		} else if dup {
			return adminV1.ErrorConflict("组合名称已存在: %s", req.Data.GetName())
		}
	}
	// 元信息更新(乐观锁 WHERE + lock_version bump,名称/说明不 bump struct_version)
	return s.comboRepo.UpdateWithTx(ctx, tx, req, current, false)
}

// ReplaceItems 全量替换组合条目(TST-05/09):原子五步(设计 §2.3)+增量启用校验。
func (s *TstTestComboService) ReplaceItems(ctx context.Context, req *hearingtestV1.ReplaceTestComboItemsRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【TST-TestCombo-ReplaceItems】请求=%s", req.String())
	if req == nil || req.GetComboId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 条目集合校验(1~200,去重)
	if err := validateReplaceItems(req.GetItems()); err != nil {
		return nil, err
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
	// 事务内五步:锁行→守卫→增量校验→先清后插→版本 bump
	err = data.WithTx(ctx, s.comboRepo.Client(), func(tx *ent.Tx) error {
		return s.guardedReplaceItemsInTx(ctx, tx, req, operator.UserId)
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// validateReplaceItems 条目集合校验:1~200 个、testItemId 非 0 且去重。
func validateReplaceItems(items []*hearingtestV1.ReplaceComboItemInput) error {
	if len(items) == 0 || len(items) > tstComboMaxItems {
		return adminV1.ErrorBadRequest("组合条目须为1~200个")
	}
	seen := make(map[uint32]struct{}, len(items))
	for _, it := range items {
		if it.GetTestItemId() == 0 {
			return adminV1.ErrorBadRequest("testItemId不能为0")
		}
		if _, ok := seen[it.GetTestItemId()]; ok {
			return adminV1.ErrorBadRequest("组合内存在重复条目: %d", it.GetTestItemId())
		}
		seen[it.GetTestItemId()] = struct{}{}
	}
	return nil
}

// guardedReplaceItemsInTx 事务内全量替换:锁行→LOCKED/预置守卫→乐观锁→增量启用校验→替换→bump。
func (s *TstTestComboService) guardedReplaceItemsInTx(ctx context.Context, tx *ent.Tx, req *hearingtestV1.ReplaceTestComboItemsRequest, operatorID uint32) error {
	current, err := s.comboRepo.GetOneForUpdate(ctx, tx, req.GetComboId())
	if err != nil {
		if ent.IsNotFound(err) {
			return adminV1.ErrorNotFound("测试组合不存在")
		}
		return adminV1.ErrorInternalServerError("lock test combo failed")
	}
	// 锁定/预置守卫
	if current.Status == tsttestcombo.StatusLocked {
		return adminV1.ErrorConflict("组合已使用锁定,不可编辑(可复制后修正)")
	}
	if current.IsPreset {
		return adminV1.ErrorConflict("预置模板不可编辑(可复制)")
	}
	// 乐观锁比对(请求级 lockVersion 字段)
	if req.GetLockVersion() != current.LockVersion {
		return adminV1.ErrorConflict("数据已被他人修改,请刷新后重试")
	}
	// 增量启用校验(新增条目须启用且所属类型启用;存量停用保留放行,PRD §4.5)
	if err := s.validateIncrementalItems(ctx, tx, req.GetComboId(), req.GetItems()); err != nil {
		return err
	}
	// 先清后插
	if err := s.comboItemRepo.ReplaceByComboIDInTx(ctx, tx, req.GetComboId(), req.GetItems(), operatorID); err != nil {
		return err
	}
	// 版本 bump(乐观锁 WHERE,0 行=并发冲突)
	n, err := s.comboRepo.BumpVersionsInTx(ctx, tx, req.GetComboId(), current.LockVersion, current.StructVersion, operatorID)
	if err != nil {
		return err
	}
	if n == 0 {
		return adminV1.ErrorConflict("数据已被他人修改,请刷新后重试")
	}
	return nil
}

// validateIncrementalItems 增量启用校验:相对当前挂载集新增的条目须存在、启用且所属类型启用。
func (s *TstTestComboService) validateIncrementalItems(ctx context.Context, tx *ent.Tx, comboID uint32, items []*hearingtestV1.ReplaceComboItemInput) error {
	// 当前挂载集(事务内一致视图)
	existRows, err := s.comboItemRepo.ListByComboIDInTx(ctx, tx, comboID)
	if err != nil {
		return err
	}
	mounted := make(map[uint32]struct{}, len(existRows))
	for _, row := range existRows {
		mounted[row.TestItemID] = struct{}{}
	}
	// 计算增量新增条目
	var newIDs []uint32
	allIDs := make([]uint32, 0, len(items))
	for _, it := range items {
		allIDs = append(allIDs, it.GetTestItemId())
		if _, ok := mounted[it.GetTestItemId()]; !ok {
			newIDs = append(newIDs, it.GetTestItemId())
		}
	}
	// 全部条目须存在(含存量,防悬空)
	entities, err := s.itemRepo.GetByIDs(ctx, allIDs)
	if err != nil {
		return err
	}
	entityByID := make(map[uint32]*ent.TstTestItem, len(entities))
	typeIDSet := make(map[uint32]struct{}, 4)
	for _, e := range entities {
		entityByID[e.ID] = e
		typeIDSet[e.TestTypeID] = struct{}{}
	}
	for _, id := range allIDs {
		if entityByID[id] == nil {
			return adminV1.ErrorBadRequest("测试条目不存在: %d", id)
		}
	}
	// 新增条目启用校验(条目 + 所属类型)
	return s.checkNewItemsEnabled(ctx, newIDs, entityByID, typeIDSet)
}

// checkNewItemsEnabled 新增条目须启用且所属类型启用(§4.1 停用语义)。
func (s *TstTestComboService) checkNewItemsEnabled(ctx context.Context, newIDs []uint32, entityByID map[uint32]*ent.TstTestItem, typeIDSet map[uint32]struct{}) error {
	if len(newIDs) == 0 {
		return nil
	}
	// 批量取类型启用态
	typeIDs := make([]uint32, 0, len(typeIDSet))
	for id := range typeIDSet {
		typeIDs = append(typeIDs, id)
	}
	types, err := s.typeRepo.GetByIDs(ctx, typeIDs)
	if err != nil {
		return err
	}
	typeEnabled := make(map[uint32]bool, len(types))
	for _, t := range types {
		typeEnabled[t.ID] = t.IsEnabled == nil || *t.IsEnabled
	}
	// 逐新增条目判定
	for _, id := range newIDs {
		e := entityByID[id]
		if e.IsEnabled != nil && !*e.IsEnabled {
			return adminV1.ErrorBadRequest("新增条目已停用,不可勾选: %s", e.Name)
		}
		if !typeEnabled[e.TestTypeID] {
			return adminV1.ErrorBadRequest("新增条目所属类型已停用,不可勾选: %s", e.Name)
		}
	}
	return nil
}

// Delete 批量删除组合:单事务+锁行+LOCKED/预置/被引用整批拒+挂载级联清理(D-1)。
func (s *TstTestComboService) Delete(ctx context.Context, req *hearingtestV1.DeleteTestComboRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【TST-TestCombo-Delete】请求=%s", req.String())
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
	// 原子批量:事务内锁行+整批守卫+级联删除
	err = data.WithTx(ctx, s.comboRepo.Client(), func(tx *ent.Tx) error {
		return s.guardedBatchDeleteInTx(ctx, tx, req.GetIds())
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// guardedBatchDeleteInTx 事务内批量删除守卫:LOCKED/预置/被活动引用/isUsed 任一命中整批拒。
func (s *TstTestComboService) guardedBatchDeleteInTx(ctx context.Context, tx *ent.Tx, ids []uint32) error {
	rows, err := s.comboRepo.GetByIDsForUpdate(ctx, tx, ids)
	if err != nil {
		return err
	}
	// 逐行守卫(LOCKED/预置直接拒;引用与 isUsed 走降级链)
	for _, row := range rows {
		if row.Status == tsttestcombo.StatusLocked {
			return adminV1.ErrorConflict("组合已使用锁定,不可删除: %s", row.Name)
		}
		if row.IsPreset {
			return adminV1.ErrorConflict("预置模板不可删除: %s", row.Name)
		}
		if n := s.activityRefCount(ctx, row.ID); n > 0 {
			return adminV1.ErrorConflict("组合已被 %d 个活动引用,不可删除: %s", n, row.Name)
		}
		used, err := s.isUsed(ctx, row.ID)
		if err != nil {
			return err
		}
		if used {
			return adminV1.ErrorConflict("组合已使用锁定,不可删除: %s", row.Name)
		}
	}
	// 挂载级联清理 + 组合删除(同事务原子,设计 D-1)
	if err := s.comboItemRepo.DeleteByComboIDsInTx(ctx, tx, ids); err != nil {
		return err
	}
	return s.comboRepo.BatchDeleteWithTx(ctx, tx, ids)
}

// Publish 发布组合(TSM-01):前置校验(非模板/非预置/条目≥1且全部启用)+幂等。
func (s *TstTestComboService) Publish(ctx context.Context, req *hearingtestV1.PublishTestComboRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【TST-TestCombo-Publish】请求=%s", req.String())
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("id is required")
	}
	// 防刷限流(publish 高风险策略)+ 幂等去重
	repeat, dk, gErr := s.guard.before(ctx, "publish", tenantKeyFromCtx(ctx), clientRequestIDFromContext(ctx))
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
	// 事务内:锁行 → 前置校验 → 发布留痕
	err = data.WithTx(ctx, s.comboRepo.Client(), func(tx *ent.Tx) error {
		return s.guardedPublishInTx(ctx, tx, req.GetId(), operator.UserId)
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// guardedPublishInTx 事务内发布:模板/预置/锁定守卫 → 幂等 → 条目非空且全部启用 → PUBLISHED。
func (s *TstTestComboService) guardedPublishInTx(ctx context.Context, tx *ent.Tx, comboID, operatorID uint32) error {
	current, err := s.comboRepo.GetOneForUpdate(ctx, tx, comboID)
	if err != nil {
		if ent.IsNotFound(err) {
			return adminV1.ErrorNotFound("测试组合不存在")
		}
		return adminV1.ErrorInternalServerError("lock test combo failed")
	}
	// 模板/预置不可发布(TSM-01③/TSM-05)
	if current.IsTemplate {
		return adminV1.ErrorConflict("模板不可发布")
	}
	if current.IsPreset {
		return adminV1.ErrorConflict("预置模板不可发布")
	}
	// 锁定终态不可再流转
	if current.Status == tsttestcombo.StatusLocked {
		return adminV1.ErrorConflict("组合已使用锁定,不可发布")
	}
	// 幂等:已发布重复发布返回成功(TSM-01)
	if current.Status == tsttestcombo.StatusPublished {
		return nil
	}
	// 条目非空且全部启用(一次批量校验,附停用清单)
	if err := s.checkPublishItems(ctx, tx, comboID); err != nil {
		return err
	}
	return s.comboRepo.PublishInTx(ctx, tx, comboID, operatorID)
}

// checkPublishItems 发布前置:条目 ≥1 且全部启用(停用清单 409 附带,TSM-01①②)。
func (s *TstTestComboService) checkPublishItems(ctx context.Context, tx *ent.Tx, comboID uint32) error {
	rows, err := s.comboItemRepo.ListByComboIDInTx(ctx, tx, comboID)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return adminV1.ErrorConflict("组合无条目,不可发布")
	}
	// 批量取条目实体判启用
	itemIDs := make([]uint32, 0, len(rows))
	for _, row := range rows {
		itemIDs = append(itemIDs, row.TestItemID)
	}
	entities, err := s.itemRepo.GetByIDs(ctx, itemIDs)
	if err != nil {
		return err
	}
	var disabled []string
	for _, e := range entities {
		if e.IsEnabled != nil && !*e.IsEnabled {
			disabled = append(disabled, e.Name)
		}
	}
	if len(disabled) > 0 {
		return adminV1.ErrorConflict("组合包含停用条目,不可发布: %s", strings.Join(disabled, ","))
	}
	return nil
}

// Unpublish 撤回发布(TSM-03):前置 isUsed==false;published_at 保留;幂等。
func (s *TstTestComboService) Unpublish(ctx context.Context, req *hearingtestV1.UnpublishTestComboRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【TST-TestCombo-Unpublish】请求=%s", req.String())
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("id is required")
	}
	// 防刷限流(unpublish 高风险策略)+ 幂等去重
	repeat, dk, gErr := s.guard.before(ctx, "unpublish", tenantKeyFromCtx(ctx), clientRequestIDFromContext(ctx))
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
	// 事务内:锁行 → 守卫 → 撤回
	err = data.WithTx(ctx, s.comboRepo.Client(), func(tx *ent.Tx) error {
		return s.guardedUnpublishInTx(ctx, tx, req.GetId())
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// guardedUnpublishInTx 事务内撤回:锁定拒 → DRAFT 幂等 → isUsed 前置 → DRAFT(留痕保留)。
func (s *TstTestComboService) guardedUnpublishInTx(ctx context.Context, tx *ent.Tx, comboID uint32) error {
	current, err := s.comboRepo.GetOneForUpdate(ctx, tx, comboID)
	if err != nil {
		if ent.IsNotFound(err) {
			return adminV1.ErrorNotFound("测试组合不存在")
		}
		return adminV1.ErrorInternalServerError("lock test combo failed")
	}
	// 锁定终态不可撤回(TSM-04)
	if current.Status == tsttestcombo.StatusLocked {
		return adminV1.ErrorConflict("组合已使用锁定,不可撤回")
	}
	// 幂等:已是 DRAFT(含模板恒 DRAFT)返回成功
	if current.Status == tsttestcombo.StatusDraft {
		return nil
	}
	// 前置 isUsed==false(被引用但无检测数据可撤回;降级恒 false 可撤回)
	used, err := s.isUsed(ctx, comboID)
	if err != nil {
		return err
	}
	if used {
		return adminV1.ErrorConflict("组合已产生检测数据,不可撤回")
	}
	return s.comboRepo.UnpublishInTx(ctx, tx, comboID)
}

// MarkUsed 锁定钩子(D-06):幂等 UPDATE(REST 仅平台运维校正;生产路径为 DAT 进程内事务调用 MarkUsedInTx)。
func (s *TstTestComboService) MarkUsed(ctx context.Context, req *hearingtestV1.MarkTestComboUsedRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【TST-TestCombo-MarkUsed】请求=%s", req.String())
	if req == nil || req.GetComboId() == 0 {
		return nil, adminV1.ErrorBadRequest("comboId is required")
	}
	// 事务内幂等锁定(0 行=已锁定/模板,均视为成功)
	err = data.WithTx(ctx, s.comboRepo.Client(), func(tx *ent.Tx) error {
		_, err := s.comboRepo.MarkUsedInTx(ctx, tx, req.GetComboId())
		return err
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// resolveCloneName 深拷贝目标名解析:用户指定名冲突直接 409;默认名重名追加序号"2",仍冲突 409(PRD §4.6)。
func (s *TstTestComboService) resolveCloneName(ctx context.Context, userName, defaultName string, isTemplate bool) (string, error) {
	// 用户显式指定:冲突由用户改名
	if strings.TrimSpace(userName) != "" {
		name := strings.TrimSpace(userName)
		if len([]rune(name)) > 50 {
			return "", adminV1.ErrorBadRequest("组合名称不超过50字符")
		}
		if dup, err := s.comboRepo.IsNameExist(ctx, name, isTemplate, 0); err != nil {
			return "", err
		} else if dup {
			return "", adminV1.ErrorConflict("组合名称已存在: %s", name)
		}
		return name, nil
	}
	// 默认名 → 追加序号2 → 仍冲突 409
	for _, candidate := range []string{defaultName, defaultName + "2"} {
		if dup, err := s.comboRepo.IsNameExist(ctx, candidate, isTemplate, 0); err != nil {
			return "", err
		} else if !dup {
			return candidate, nil
		}
	}
	return "", adminV1.ErrorConflict("默认名称已占用,请显式指定名称: %s", defaultName)
}

// cloneComboInTx 深拷贝组合(组合行字段重置 + 挂载全量复制,单事务;PRD §4.6~4.8 公共实现)。
func (s *TstTestComboService) cloneComboInTx(ctx context.Context, tx *ent.Tx, source *ent.TstTestCombo, name string, asTemplate bool, sourceType hearingtestV1.ComboSourceType, operatorID uint32) (*ent.TstTestCombo, error) {
	// 组合行:生命周期/锁定/发布留痕强制重置,仅保留业务结构
	dto := &hearingtestV1.TestCombo{
		Name:          trans.Ptr(name),
		IsTemplate:    trans.Ptr(asTemplate),
		Status:        trans.Ptr(hearingtestV1.TestComboStatus_DRAFT),
		StructVersion: trans.Ptr(uint32(1)),
		SourceType:    trans.Ptr(sourceType),
		SourceId:      trans.Ptr(source.ID),
		IsEnabled:     trans.Ptr(true),
		CreatedBy:     trans.Ptr(operatorID),
	}
	if source.Description != nil {
		dto.Description = trans.Ptr(*source.Description)
	}
	created, err := s.comboRepo.CreateWithTx(ctx, tx, dto)
	if err != nil {
		return nil, err
	}
	// 挂载全量复制
	if err := s.comboItemRepo.CopyItemsInTx(ctx, tx, source.ID, created.ID, operatorID); err != nil {
		return nil, err
	}
	return created, nil
}

// cloneComboFlow 深拷贝公共编排:守卫(guard)→取源→名解析→事务克隆(三入口复用)。
func (s *TstTestComboService) cloneComboFlow(ctx context.Context, endpoint string, sourceID uint32, userName, nameSuffix string, asTemplate bool, sourceType hearingtestV1.ComboSourceType) (created *ent.TstTestCombo, err error) {
	repeat, dk, gErr := s.guard.before(ctx, endpoint, tenantKeyFromCtx(ctx), clientRequestIDFromContext(ctx))
	if gErr != nil {
		return nil, gErr
	}
	if repeat {
		return nil, nil // 幂等重复:调用方返回空成功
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
	// 取源组合(任意状态,含 LOCKED/预置——D-06 锁定后修正的唯一出路)
	source, err := s.comboRepo.GetOne(ctx, sourceID)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("源组合不存在")
		}
		return nil, adminV1.ErrorInternalServerError("查询源组合失败")
	}
	// 目标名解析(默认"{源名}{后缀}")
	name, err := s.resolveCloneName(ctx, userName, source.Name+nameSuffix, asTemplate)
	if err != nil {
		return nil, err
	}
	// 事务克隆
	err = data.WithTx(ctx, s.comboRepo.Client(), func(tx *ent.Tx) error {
		created, err = s.cloneComboInTx(ctx, tx, source, name, asTemplate, sourceType, operator.UserId)
		return err
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// SaveAsTemplate 转存模板(TST-06):任意状态组合深拷贝为模板,源不受影响。
func (s *TstTestComboService) SaveAsTemplate(ctx context.Context, req *hearingtestV1.SaveComboAsTemplateRequest) (*emptypb.Empty, error) {
	s.log.Infof("【TST-TestCombo-SaveAsTemplate】请求=%s", req.String())
	if req == nil || req.GetSourceId() == 0 {
		return nil, adminV1.ErrorBadRequest("sourceId is required")
	}
	if _, err := s.cloneComboFlow(ctx, "save-as-template", req.GetSourceId(), req.GetName(), "-模板", true, hearingtestV1.ComboSourceType_COPY); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// FromTemplate 从模板创建组合(TST-07):校验模板身份,响应附停用条目警告清单。
func (s *TstTestComboService) FromTemplate(ctx context.Context, req *hearingtestV1.ComboFromTemplateRequest) (*hearingtestV1.ComboFromTemplateResponse, error) {
	s.log.Infof("【TST-TestCombo-FromTemplate】请求=%s", req.String())
	if req == nil || req.GetTemplateId() == 0 {
		return nil, adminV1.ErrorBadRequest("templateId is required")
	}
	// 模板身份校验
	tpl, err := s.comboRepo.GetOne(ctx, req.GetTemplateId())
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("模板不存在")
		}
		return nil, adminV1.ErrorInternalServerError("查询模板失败")
	}
	if !tpl.IsTemplate {
		return nil, adminV1.ErrorBadRequest("指定组合不是模板")
	}
	created, err := s.cloneComboFlow(ctx, "from-template", req.GetTemplateId(), req.GetName(), "-副本", false, hearingtestV1.ComboSourceType_TEMPLATE)
	if err != nil {
		return nil, err
	}
	// 幂等重复:空成功
	if created == nil {
		return &hearingtestV1.ComboFromTemplateResponse{}, nil
	}
	// 停用条目警告清单(创建成功仍返回,发布时强制拦截,PRD §4.7)
	disabled, err := s.disabledItemIDsOf(ctx, created.ID)
	if err != nil {
		return nil, err
	}
	return &hearingtestV1.ComboFromTemplateResponse{DisabledItemIds: disabled}, nil
}

// disabledItemIDsOf 组合挂载中已停用的条目 ID 清单(警告用)。
func (s *TstTestComboService) disabledItemIDsOf(ctx context.Context, comboID uint32) ([]uint32, error) {
	rows, err := s.comboItemRepo.ListByComboID(ctx, comboID)
	if err != nil {
		return nil, err
	}
	itemIDs := make([]uint32, 0, len(rows))
	for _, row := range rows {
		itemIDs = append(itemIDs, row.TestItemID)
	}
	entities, err := s.itemRepo.GetByIDs(ctx, itemIDs)
	if err != nil {
		return nil, err
	}
	var disabled []uint32
	for _, e := range entities {
		if e.IsEnabled != nil && !*e.IsEnabled {
			disabled = append(disabled, e.ID)
		}
	}
	return disabled, nil
}

// Copy 复制组合(TST-08):含 LOCKED/预置源,副本模板身份跟随源,恒可编辑。
func (s *TstTestComboService) Copy(ctx context.Context, req *hearingtestV1.CopyTestComboRequest) (*emptypb.Empty, error) {
	s.log.Infof("【TST-TestCombo-Copy】请求=%s", req.String())
	if req == nil || req.GetSourceId() == 0 {
		return nil, adminV1.ErrorBadRequest("sourceId is required")
	}
	// 副本模板身份跟随源(模板复制出模板,组合复制出组合)
	source, err := s.comboRepo.GetOne(ctx, req.GetSourceId())
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("源组合不存在")
		}
		return nil, adminV1.ErrorInternalServerError("查询源组合失败")
	}
	if _, err := s.cloneComboFlow(ctx, "copy", req.GetSourceId(), req.GetName(), "-副本", source.IsTemplate, hearingtestV1.ComboSourceType_COPY); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// GetUsage 使用情况(TST-11):被引用活动明细+合计人次;ACT/DAT 未启用或熔断时降级返回
// degraded=true 空列表(M1 交付形态,真实聚合随 ACT/DAT 上线经 repo.AggregateUsage 生效)。
func (s *TstTestComboService) GetUsage(ctx context.Context, req *hearingtestV1.GetTestComboUsageRequest) (*hearingtestV1.TestComboUsageResponse, error) {
	s.log.Infof("【TST-TestCombo-GetUsage】请求=%s", req.String())
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("id is required")
	}
	// 组合存在性校验(404)
	exist, err := s.comboRepo.IsExist(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	if !exist {
		return nil, adminV1.ErrorNotFound("测试组合不存在")
	}
	// 降级链:开关关闭/熔断 OPEN → degraded 空列表(前端提示"活动/检测模块未启用")
	if !s.actDatEnabled || s.breaker.allowDegraded() {
		return degradedUsageResponse(), nil
	}
	// 真实聚合(单次聚合 SQL 契约;ACT/DAT 上线前 repo 返回错误 → 计入熔断并降级)
	resp, err := s.comboRepo.AggregateUsage(ctx, req.GetId())
	if err != nil {
		s.breaker.recordFailure()
		s.log.Warnf("ACT/DAT usage 聚合失败,降级返回: %s", err.Error())
		return degradedUsageResponse(), nil
	}
	s.breaker.recordSuccess()
	return resp, nil
}

// degradedUsageResponse 降级形态响应(契约字段与 PRD §4.11 完全一致,前端一次对接不返工)。
func degradedUsageResponse() *hearingtestV1.TestComboUsageResponse {
	return &hearingtestV1.TestComboUsageResponse{
		Activities:        nil,
		TotalSubjectCount: trans.Ptr(uint64(0)),
		Degraded:          trans.Ptr(true),
	}
}
