package service

import (
	"context"
	"regexp"
	"strconv"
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
	"go-wind-admin/app/admin/service/internal/data/ent/tsttesttype"

	"go-wind-admin/pkg/middleware/auth"
)

// tstCodePattern 类型/条目编码格式(PRD §5.1:大写字母开头,大写字母/数字/下划线,总长 2~50)。
var tstCodePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,49}$`)

// tstTypeImmutableFields 类型恒不可变字段(Immutable 列,mask 触碰即拒)。
var tstTypeImmutableFields = map[string]struct{}{
	"code":      {},
	"is_preset": {},
	"isPreset":  {},
}

// maskTouchesFields 判断 update_mask 是否触碰指定字段集合(nil/空 mask 返回 false 由调用方另行判定)。
func maskTouchesFields(paths []string, fields map[string]struct{}) bool {
	for _, p := range paths {
		if _, ok := fields[p]; ok {
			return true
		}
	}
	return false
}

// validateTestTypeBasic 校验类型名称/编码格式(PRD §5.1)。
func validateTestTypeBasic(name, code string, requireCode bool) error {
	// 名称必填且 ≤50 字符
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || len([]rune(trimmed)) > 50 {
		return adminV1.ErrorBadRequest("类型名称必填且不超过50字符")
	}
	// 编码格式(创建必填;更新不允许出现,由 Immutable 守卫拦)
	if requireCode && !tstCodePattern.MatchString(code) {
		return adminV1.ErrorBadRequest("类型编码格式非法(大写字母开头,大写字母/数字/下划线,2~50位)")
	}
	return nil
}

// TstTestTypeService 测试类型 BFF 服务(TST-01)。
type TstTestTypeService struct {
	// 嵌入 HTTP server 接口,覆写全部方法
	adminV1.TstTestTypeServiceHTTPServer

	log      *log.Helper
	typeRepo *data.TstTestTypeRepo
	itemRepo *data.TstTestItemRepo // 条目计数聚合 + 删除守卫
	guard    *writeGuard           // 写接口防刷/幂等(复用 QUE 公共守卫)
}

// NewTstTestTypeService 构造测试类型服务。
func NewTstTestTypeService(ctx *bootstrap.Context, typeRepo *data.TstTestTypeRepo, itemRepo *data.TstTestItemRepo, rdb *redis.Client) *TstTestTypeService {
	return &TstTestTypeService{
		log:      ctx.NewLoggerHelper("tst/test-type/service/admin-service"),
		typeRepo: typeRepo,
		itemRepo: itemRepo,
		guard:    newWriteGuard(rdb),
	}
}

// List 分页查询测试类型列表(回填条目计数,单次 GroupBy 禁循环查库)。
func (s *TstTestTypeService) List(ctx context.Context, req *paginationV1.PagingRequest) (*hearingtestV1.ListTestTypeResponse, error) {
	s.log.Infof("【TST-TestType-List】请求=%s", req.String())
	resp, err := s.typeRepo.List(ctx, req)
	if err != nil {
		return nil, err
	}
	// 批量回填条目计数(item_count 非 DB 列)
	if err := s.populateItemCounts(ctx, resp.GetItems()); err != nil {
		return nil, err
	}
	return resp, nil
}

// populateItemCounts 批量回填类型的条目计数(防 N+1)。
func (s *TstTestTypeService) populateItemCounts(ctx context.Context, items []*hearingtestV1.TestType) error {
	if len(items) == 0 {
		return nil
	}
	// 收集类型 ID
	ids := make([]uint32, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.GetId())
	}
	// 一次 GroupBy 聚合并回填
	countMap, err := s.itemRepo.CountByTypeIDs(ctx, ids)
	if err != nil {
		return err
	}
	for _, it := range items {
		it.ItemCount = trans.Ptr(countMap[it.GetId()])
	}
	return nil
}

// Get 查询测试类型详情(含条目计数)。
func (s *TstTestTypeService) Get(ctx context.Context, req *hearingtestV1.GetTestTypeRequest) (*hearingtestV1.TestTypeDetailResponse, error) {
	s.log.Infof("【TST-TestType-Get】请求=%s", req.String())
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	dto, err := s.typeRepo.Get(ctx, req)
	if err != nil {
		// 详情不存在 → 404(不泄漏存在性差异)
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("测试类型不存在")
		}
		return nil, err
	}
	// 回填条目计数
	if dto != nil {
		countMap, err := s.itemRepo.CountByTypeIDs(ctx, []uint32{req.GetId()})
		if err != nil {
			return nil, err
		}
		dto.ItemCount = trans.Ptr(countMap[req.GetId()])
	}
	return &hearingtestV1.TestTypeDetailResponse{Data: dto}, nil
}

// Create 创建测试类型:入口校验 + 防刷/幂等 + 格式校验 + 唯一前置查重 + 写操作人。
func (s *TstTestTypeService) Create(ctx context.Context, req *hearingtestV1.CreateTestTypeRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【TST-TestType-Create】请求=%s", req.String())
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
	// 格式校验 + 唯一前置查重(DB 唯一索引兜底)
	if err = s.validateCreateUniqueness(ctx, req.Data); err != nil {
		return nil, err
	}
	// 用户侧创建不允许自封预置(预置仅种子写入)
	req.Data.IsPreset = trans.Ptr(false)
	req.Data.CreatedBy = trans.Ptr(operator.UserId)
	if err = s.typeRepo.Create(ctx, req); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// validateCreateUniqueness 创建前置校验:格式 + code/name 租户内唯一。
func (s *TstTestTypeService) validateCreateUniqueness(ctx context.Context, d *hearingtestV1.TestType) error {
	// 名称/编码格式
	if err := validateTestTypeBasic(d.GetName(), d.GetCode(), true); err != nil {
		return err
	}
	// code 唯一
	if dup, err := s.typeRepo.IsCodeExist(ctx, d.GetCode()); err != nil {
		return err
	} else if dup {
		return adminV1.ErrorConflict("类型编码已存在: %s", d.GetCode())
	}
	// name 唯一
	if dup, err := s.typeRepo.IsNameExist(ctx, strings.TrimSpace(d.GetName()), 0); err != nil {
		return err
	} else if dup {
		return adminV1.ErrorConflict("类型名称已存在: %s", d.GetName())
	}
	return nil
}

// Update 更新测试类型:防刷/幂等 + Immutable 守卫 + 预置守卫(事务内 FOR UPDATE 防 TOCTOU)。
func (s *TstTestTypeService) Update(ctx context.Context, req *hearingtestV1.UpdateTestTypeRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【TST-TestType-Update】请求=%s", req.String())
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
	// 名称格式(出现在更新数据中时)
	if req.Data.Name != nil {
		if err = validateTestTypeBasic(req.Data.GetName(), "", false); err != nil {
			return nil, err
		}
	}
	// 写操作人与 ID
	req.Data.Id = trans.Ptr(req.GetId())
	req.Data.UpdatedBy = trans.Ptr(operator.UserId)
	// mask 非 nil 时追加 updated_by
	if req.UpdateMask != nil {
		req.UpdateMask.Paths = append(req.UpdateMask.Paths, "updated_by")
	}
	// 事务内 FOR UPDATE + 守卫 + 更新(关闭 TOCTOU)
	err = data.WithTx(ctx, s.typeRepo.Client(), func(tx *ent.Tx) error {
		return s.guardedUpdateInTx(ctx, tx, req)
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// guardedUpdateInTx 事务内执行守卫判定与更新:Immutable 字段拒改、预置类型名称拒改、名称唯一。
func (s *TstTestTypeService) guardedUpdateInTx(ctx context.Context, tx *ent.Tx, req *hearingtestV1.UpdateTestTypeRequest) error {
	// 锁类型行
	current, err := s.typeRepo.GetOneForUpdate(ctx, tx, req.GetId())
	if err != nil {
		if ent.IsNotFound(err) {
			return adminV1.ErrorNotFound("测试类型不存在")
		}
		return adminV1.ErrorInternalServerError("lock test type failed")
	}
	paths := req.GetUpdateMask().GetPaths()
	// Immutable 字段(code/is_preset)出现在 mask 即拒
	if maskTouchesFields(paths, tstTypeImmutableFields) {
		return adminV1.ErrorConflict("类型编码建后不可修改")
	}
	// 预置类型:name 出现在 mask(或 mask 缺失=全量更新)即拒
	if current.IsPreset && (req.UpdateMask == nil || maskTouchesFields(paths, map[string]struct{}{"name": {}})) {
		return adminV1.ErrorConflict("预置类型名称不可修改")
	}
	// 名称变更时租户内唯一(排除自身)
	if req.Data.Name != nil {
		if dup, err := s.typeRepo.IsNameExist(ctx, strings.TrimSpace(req.Data.GetName()), req.GetId()); err != nil {
			return err
		} else if dup {
			return adminV1.ErrorConflict("类型名称已存在: %s", req.Data.GetName())
		}
	}
	// 放行更新(泛型 UpdateX,普通客户端连接不可用——事务内直接用 repo Update 的事务变体)
	return s.updateInTx(ctx, tx, req)
}

// updateInTx 事务内落更新(复用 repo 公共 setter 语义,经事务 builder)。
func (s *TstTestTypeService) updateInTx(ctx context.Context, tx *ent.Tx, req *hearingtestV1.UpdateTestTypeRequest) error {
	if err := s.typeRepo.UpdateWithTx(ctx, tx, req); err != nil {
		s.log.Errorf("更新测试类型失败: %s", err.Error())
		return err
	}
	return nil
}

// Delete 批量删除类型:单事务 + FOR UPDATE + 预置/被引用整批拒(附 typeId→itemCount 明细)。
func (s *TstTestTypeService) Delete(ctx context.Context, req *hearingtestV1.DeleteTestTypeRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【TST-TestType-Delete】请求=%s", req.String())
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
	err = data.WithTx(ctx, s.typeRepo.Client(), func(tx *ent.Tx) error {
		return s.guardedBatchDeleteInTx(ctx, tx, req.GetIds())
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// guardedBatchDeleteInTx 事务内批量删除守卫:锁行 → 预置拒 → 条目引用计数整批判定 → 删除。
func (s *TstTestTypeService) guardedBatchDeleteInTx(ctx context.Context, tx *ent.Tx, ids []uint32) error {
	// 锁所涉类型行(关闭"检查后新挂条目"的 TOCTOU)
	rows, err := tx.TstTestType.Query().Where(tsttesttype.IDIn(ids...)).ForUpdate().All(ctx)
	if err != nil {
		return adminV1.ErrorInternalServerError("lock test types failed")
	}
	// 任一预置 → 整批拒
	for _, row := range rows {
		if row.IsPreset {
			return adminV1.ErrorConflict("预置类型不可删除: %s", row.Name)
		}
	}
	// 批量条目计数(一次 GroupBy,任一被引用整批拒并附明细)
	countMap, err := s.itemRepo.CountByTypeIDs(ctx, ids)
	if err != nil {
		return err
	}
	if len(countMap) > 0 {
		var sb strings.Builder
		sb.WriteString("类型下存在条目,整批拒绝删除: ")
		first := true
		// 拼接 typeId→itemCount 明细
		for tid, cnt := range countMap {
			if !first {
				sb.WriteString("; ")
			}
			sb.WriteString("type=" + strconv.FormatUint(uint64(tid), 10) + " items=" + strconv.FormatUint(uint64(cnt), 10))
			first = false
		}
		return adminV1.ErrorConflict("%s", sb.String())
	}
	// 全部通过 → 事务内删除
	return s.typeRepo.BatchDeleteWithTx(ctx, tx, ids)
}
