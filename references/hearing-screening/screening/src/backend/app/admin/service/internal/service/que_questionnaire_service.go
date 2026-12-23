package service

import (
	"context"
	"strings"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/redis/go-redis/v9"
	"github.com/tx7do/go-utils/trans"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	questionnaireV1 "go-wind-admin/api/gen/go/questionnaire/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/problem"
	"go-wind-admin/app/admin/service/internal/data/ent/questionnaire"
	"go-wind-admin/app/admin/service/internal/data/ent/questionnaireitem"

	"go-wind-admin/pkg/middleware/auth"
)

// 结构/计分变更字段集合:变更时 struct_version 自增(纯元信息 name/description 不增,AC-09)。
var structBumpFields = map[string]struct{}{
	"items":           {},
	"required":        {},
	"override_title":  {},
	"override_config": {},
	"sort_order":      {},
	"scoring_rules":   {},
}

// shouldBumpStructVersion 判断字段变更是否触发 struct_version 自增。
func shouldBumpStructVersion(field string) bool {
	_, ok := structBumpFields[field]
	return ok
}

// maskBumpsStructVersion 判断 update_mask 是否含任一结构变更字段。
func maskBumpsStructVersion(paths []string) bool {
	for _, p := range paths {
		if shouldBumpStructVersion(p) {
			return true
		}
	}
	return false
}

// QuestionnaireService 问卷 BFF 服务(QUE-04~QUE-12)。
// 本任务(0008)落地:List/Get/Create(壳)/Update(元信息+乐观锁+struct bump)/Delete/CreateItem/UpdateItem/DeleteItem。
// 0009(clone)/0010(publish)/0011(usage)/0012(scoring)续写对应方法。
type QuestionnaireService struct {
	// 嵌入 HTTP server 接口(无 Unimplemented handler,须实现全部 RPC)
	adminV1.QuestionnaireServiceHTTPServer

	log               *log.Helper
	questionnaireRepo *data.QuestionnaireRepo
	itemRepo          *data.QuestionnaireItemRepo
	problemRepo       *data.ProblemRepo
	actDatEnabled     bool            // 0005 注入,isUsed/GetUsage 降级开关
	breaker           *circuitBreaker // 跨表查询熔断器(act_dat_enabled=true 时启用)
	rdb               *redis.Client   // 幂等/防刷(PRD §5.3;nil 降级)
	guard             *writeGuard     // 写接口前置守卫
}

// NewQuestionnaireService 构造问卷服务。
func NewQuestionnaireService(ctx *bootstrap.Context, questionnaireRepo *data.QuestionnaireRepo, itemRepo *data.QuestionnaireItemRepo, problemRepo *data.ProblemRepo, actDatEnabled bool, rdb *redis.Client) *QuestionnaireService {
	return &QuestionnaireService{
		log:               ctx.NewLoggerHelper("que/questionnaire/service/admin-service"),
		questionnaireRepo: questionnaireRepo,
		itemRepo:          itemRepo,
		problemRepo:       problemRepo,
		actDatEnabled:     actDatEnabled,
		// 熔断器:30s 窗口/10 次失败→OPEN 60s→HALF_OPEN 探测(PRD §4.9)
		breaker: newCircuitBreaker(30, 10, 60),
		rdb:     rdb,
		guard:   newWriteGuard(rdb),
	}
}

// ProvideActDatEnabled Wire provider:构造期从 data.yaml 读取 act_dat_enabled flag 注入 NewQuestionnaireService。
// 改 YAML 须重启(kratos-bootstrap 构造期一次性读取)。
func ProvideActDatEnabled() bool {
	return data.LoadActDatEnabled("configs/data.yaml")
}

// List 分页查询问卷列表。
func (s *QuestionnaireService) List(ctx context.Context, req *paginationV1.PagingRequest) (*questionnaireV1.ListQuestionnaireResponse, error) {
	s.log.Infof("【QUE-Questionnaire-List】请求=%s", req.String())
	return s.questionnaireRepo.List(ctx, req)
}

// Get 查询问卷详情(含题目挂载)。
func (s *QuestionnaireService) Get(ctx context.Context, req *questionnaireV1.GetQuestionnaireRequest) (*questionnaireV1.QuestionnaireDetailResponse, error) {
	s.log.Infof("【QUE-Questionnaire-Get】请求=%s", req.String())
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 取问卷 DTO(支持 view_mask 投影)
	dto, err := s.questionnaireRepo.Get(ctx, req)
	if err != nil {
		return nil, err
	}
	// 批量加载题目挂载(按 sort_order 升序,防 N+1)
	items, err := s.itemRepo.ListByQuestionnaireID(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	return &questionnaireV1.QuestionnaireDetailResponse{Data: dto, Items: items}, nil
}

// Create 新建问卷壳(QUE-04):防刷/幂等 + status=DRAFT,is_template=false,source_type=NEW,struct_version=1,lock_version=0。
func (s *QuestionnaireService) Create(ctx context.Context, req *questionnaireV1.CreateQuestionnaireRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Questionnaire-Create】请求=%s", req.String())
	// 入口校验
	if req == nil || req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	if strings.TrimSpace(req.Data.GetName()) == "" {
		return nil, adminV1.ErrorBadRequest("questionnaire name is required")
	}
	// 防刷限流 + 幂等去重前置(PRD §5.3)
	repeat, dk, gErr := s.guard.before(ctx, "questionnaires.create", tenantKeyFromCtx(ctx), clientRequestIDFromContext(ctx))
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
	d := req.Data
	// 初始化生命周期/版本/溯源字段(壳)
	d.Status = questionnaireV1.QuestionnaireStatus_DRAFT.Enum()
	d.StructVersion = trans.Ptr(uint32(1))
	d.LockVersion = trans.Ptr(uint32(0))
	d.SourceType = questionnaireV1.SourceType_NEW.Enum()
	d.SourceId = nil
	d.CreatedBy = trans.Ptr(operator.UserId)
	// 落库((tenant,name,is_template) DB 唯一索引兜底)
	if err := s.questionnaireRepo.Create(ctx, req); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// Update 元信息编辑:防刷/幂等 + 规范序列 BEGIN→FOR UPDATE→锁定守卫→比 lock_version→UPDATE bump→COMMIT。
func (s *QuestionnaireService) Update(ctx context.Context, req *questionnaireV1.UpdateQuestionnaireRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Questionnaire-Update】请求=%s", req.String())
	// 入口校验
	if req == nil || req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	if req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("id is required")
	}
	// 防刷限流 + 幂等去重前置(PRD §5.3)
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
	req.Data.Id = trans.Ptr(req.GetId())
	req.Data.UpdatedBy = trans.Ptr(operator.UserId)
	if req.UpdateMask != nil {
		req.UpdateMask.Paths = append(req.UpdateMask.Paths, "updated_by")
	}
	// 事务内:锁行 + 锁定守卫 + 乐观锁 + 版本 bump
	err = data.WithTx(ctx, s.questionnaireRepo.Client(), func(tx *ent.Tx) error {
		// 锁行(关闭并发编辑竞态 + 锁定守卫)
		q, err := tx.Questionnaire.Query().
			Where(questionnaire.IDEQ(req.GetId())).
			ForUpdate().
			Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return adminV1.ErrorNotFound("questionnaire not found")
			}
			return adminV1.ErrorInternalServerError("lock questionnaire failed")
		}
		// 锁定守卫(LOCKED 终态禁结构编辑/元信息编辑)
		if q.Status == questionnaire.StatusLocked {
			return adminV1.ErrorConflict("questionnaire is locked, cannot edit")
		}
		// 比 lock_version(不一致 → stale,客户端须 re-GET)
		if q.LockVersion != req.Data.GetLockVersion() {
			return adminV1.ErrorConflict("stale lock_version")
		}
		// scoring_rules 校验(data 设置时校验 levels 合法性,AC-12)
		if req.Data.ScoringRules != nil {
			if err := validateScoringRules(req.Data.GetScoringRules()); err != nil {
				return adminV1.ErrorBadRequest("invalid scoring_rules: %s", err.Error())
			}
		}
		// 纯元信息不 bump;结构字段(scoring_rules)变更 bump
		bumpStruct := maskBumpsStructVersion(req.GetUpdateMask().GetPaths())
		// 事务内更新 + 版本 bump
		return s.questionnaireRepo.UpdateWithTx(ctx, tx, req, q, bumpStruct)
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// Delete 批量删除问卷:防刷/幂等 + 单事务内 FOR UPDATE 锁行 + 状态校验(含 LOCKED 整批拒)+ 级联清理 items + 删问卷(AC-25)。
func (s *QuestionnaireService) Delete(ctx context.Context, req *questionnaireV1.DeleteQuestionnaireRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Questionnaire-Delete】请求=%s", req.String())
	if req == nil || len(req.GetIds()) == 0 {
		return nil, adminV1.ErrorBadRequest("ids required")
	}
	ids := req.GetIds()
	// 防刷限流 + 幂等去重前置(PRD §5.3)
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
	// 事务内:锁所涉问卷行 + LOCKED 整批拒 + 级联清理 items + 删问卷(预检与删除同事务,关闭 TOCTOU)
	err = data.WithTx(ctx, s.questionnaireRepo.Client(), func(tx *ent.Tx) error {
		// 锁所涉问卷行(FOR UPDATE,与 Problem 批删一致,AC-25)
		qs, qErr := tx.Questionnaire.Query().
			Where(questionnaire.IDIn(ids...)).
			ForUpdate().
			All(ctx)
		if qErr != nil {
			return adminV1.ErrorInternalServerError("query questionnaires failed")
		}
		// 含 LOCKED 项 → 整批拒(附明细)
		if locked := collectLockedNames(qs); len(locked) > 0 {
			return adminV1.ErrorConflict("batch delete refused, locked questionnaires: %s", strings.Join(locked, ", "))
		}
		// 级联清理题目挂载(一次 IN,questionnaire_id 命中删除集合)
		if _, dErr := tx.QuestionnaireItem.Delete().
			Where(questionnaireitem.QuestionnaireIDIn(ids...)).
			Exec(ctx); dErr != nil {
			return adminV1.ErrorInternalServerError("clear questionnaire items failed")
		}
		return s.questionnaireRepo.BatchDeleteWithTx(ctx, tx, ids)
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// collectLockedNames 从问卷实体集合提取 LOCKED 态问卷名(供批量删除整批拒绝明细)。
func collectLockedNames(qs []*ent.Questionnaire) []string {
	// 收集 LOCKED 态名称(批量,禁循环单条 DB 查询)
	locked := make([]string, 0)
	for _, q := range qs {
		if q.Status == questionnaire.StatusLocked {
			locked = append(locked, q.Name)
		}
	}
	return locked
}

// CreateItem 挂载题目:防刷/幂等 + 锁定守卫 + 校验 problem 存在且 enabled + 唯一挂载 + struct_version bump。
func (s *QuestionnaireService) CreateItem(ctx context.Context, req *questionnaireV1.CreateQuestionnaireItemRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Questionnaire-CreateItem】请求=%s", req.String())
	if req == nil || req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	qid := req.GetQuestionnaireId()
	if qid == 0 || req.Data.GetProblemId() == 0 {
		return nil, adminV1.ErrorBadRequest("questionnaire_id and problem_id are required")
	}
	// 防刷限流 + 幂等去重前置(PRD §5.3)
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
	req.Data.QuestionnaireId = trans.Ptr(qid)
	req.Data.CreatedBy = trans.Ptr(operator.UserId)
	// override_config 键边界校验(AC-22:仅 weight/multiSelectAgg,禁覆盖选项 score)
	if req.Data.OverrideConfig != nil {
		if vErr := validateOverrideConfig(req.Data.GetOverrideConfig()); vErr != nil {
			return nil, adminV1.ErrorBadRequest("invalid override_config: %s", vErr.Error())
		}
	}
	// 事务内:锁问卷 + 锁定守卫 + 校验 + 插挂载 + struct bump
	err = data.WithTx(ctx, s.questionnaireRepo.Client(), func(tx *ent.Tx) error {
		// 锁问卷 + 锁定守卫
		q, err := tx.Questionnaire.Query().
			Where(questionnaire.IDEQ(qid)).
			ForUpdate().
			Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return adminV1.ErrorNotFound("questionnaire not found")
			}
			return adminV1.ErrorInternalServerError("lock questionnaire failed")
		}
		if q.Status == questionnaire.StatusLocked {
			return adminV1.ErrorConflict("questionnaire is locked, cannot add item")
		}
		// 校验 problem 存在且 is_enabled(不存在/禁用统一 400 'problem not available',PRD §4.8)
		problemDTO, err := s.problemRepo.Get(ctx, &questionnaireV1.GetProblemRequest{
			QueryBy: &questionnaireV1.GetProblemRequest_Id{Id: req.Data.GetProblemId()},
		})
		if err != nil {
			// 问题不存在 → 透传原始 ent NotFound 会变 500,这里收口为 400 problem not available
			if ent.IsNotFound(err) {
				return adminV1.ErrorBadRequest("problem not available")
			}
			return err
		}
		if !problemDTO.GetIsEnabled() {
			return adminV1.ErrorBadRequest("problem not available")
		}
		// 唯一挂载冲突(questionnaire_id,problem_id)
		exist, err := s.itemRepo.ExistsByQuestionnaireProblem(ctx, qid, req.Data.GetProblemId())
		if err != nil {
			return err
		}
		if exist {
			return adminV1.ErrorConflict("problem already mounted in this questionnaire")
		}
		// 插入挂载(事务内)
		if err := s.itemRepo.CreateInTx(ctx, tx, req.Data); err != nil {
			return err
		}
		// struct_version 自增
		return s.questionnaireRepo.IncrementStructVersionInTx(ctx, tx, qid, q.StructVersion)
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// UpdateItem 改挂载(override/required/sort_order):防刷/幂等 + 锁定守卫 + struct_version bump。
func (s *QuestionnaireService) UpdateItem(ctx context.Context, req *questionnaireV1.UpdateQuestionnaireItemRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Questionnaire-UpdateItem】请求=%s", req.String())
	if req == nil || req.Data == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 防刷限流 + 幂等去重前置(PRD §5.3)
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
	req.Data.Id = trans.Ptr(req.GetId())
	req.Data.UpdatedBy = trans.Ptr(operator.UserId)
	if req.UpdateMask != nil {
		req.UpdateMask.Paths = append(req.UpdateMask.Paths, "updated_by")
	}
	// override_config 键边界校验(AC-22:仅 weight/multiSelectAgg,禁覆盖选项 score)
	if req.Data.OverrideConfig != nil {
		if vErr := validateOverrideConfig(req.Data.GetOverrideConfig()); vErr != nil {
			return nil, adminV1.ErrorBadRequest("invalid override_config: %s", vErr.Error())
		}
	}
	// 事务内:锁问卷 + 锁定守卫 + 改挂载 + struct bump
	err = data.WithTx(ctx, s.questionnaireRepo.Client(), func(tx *ent.Tx) error {
		// 锁问卷(通过 item 反查所属问卷,或直接 req.GetQuestionnaireId())
		qid := req.GetQuestionnaireId()
		q, err := tx.Questionnaire.Query().
			Where(questionnaire.IDEQ(qid)).
			ForUpdate().
			Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return adminV1.ErrorNotFound("questionnaire not found")
			}
			return adminV1.ErrorInternalServerError("lock questionnaire failed")
		}
		if q.Status == questionnaire.StatusLocked {
			return adminV1.ErrorConflict("questionnaire is locked, cannot update item")
		}
		// 归属校验(P1-3):item 必须挂载在被锁问卷上,防跨问卷改挂载绕过 LOCKED 守卫、污染他问卷结构
		ownerQid, err := s.itemRepo.GetQuestionnaireIDInTx(ctx, tx, req.GetId())
		if err != nil {
			return err
		}
		if ownerQid != qid {
			return adminV1.ErrorBadRequest("条目不属于该问卷")
		}
		// 改挂载(事务内)
		if err := s.itemRepo.UpdateWithTx(ctx, tx, req); err != nil {
			return err
		}
		// override/required/sort_order 变更触发 struct bump
		return s.questionnaireRepo.IncrementStructVersionInTx(ctx, tx, qid, q.StructVersion)
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// DeleteItem 移除挂载(不改问题库):防刷/幂等 + 锁定守卫 + struct_version bump。
func (s *QuestionnaireService) DeleteItem(ctx context.Context, req *questionnaireV1.DeleteQuestionnaireItemRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Questionnaire-DeleteItem】请求=%s", req.String())
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("id required")
	}
	qid := req.GetQuestionnaireId()
	// 防刷限流 + 幂等去重前置(PRD §5.3)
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
	// 事务内:锁问卷 + 锁定守卫 + 删挂载 + struct bump
	err = data.WithTx(ctx, s.questionnaireRepo.Client(), func(tx *ent.Tx) error {
		q, err := tx.Questionnaire.Query().
			Where(questionnaire.IDEQ(qid)).
			ForUpdate().
			Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return adminV1.ErrorNotFound("questionnaire not found")
			}
			return adminV1.ErrorInternalServerError("lock questionnaire failed")
		}
		if q.Status == questionnaire.StatusLocked {
			return adminV1.ErrorConflict("questionnaire is locked, cannot delete item")
		}
		// 归属校验(P1-3):item 必须挂载在被锁问卷上,防跨问卷删挂载绕过 LOCKED 守卫
		ownerQid, err := s.itemRepo.GetQuestionnaireIDInTx(ctx, tx, req.GetId())
		if err != nil {
			return err
		}
		if ownerQid != qid {
			return adminV1.ErrorBadRequest("条目不属于该问卷")
		}
		// 删挂载(事务内)
		if err := s.itemRepo.DeleteByIDInTx(ctx, tx, req.GetId()); err != nil {
			return err
		}
		// struct_version 自增
		return s.questionnaireRepo.IncrementStructVersionInTx(ctx, tx, qid, q.StructVersion)
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// resetCloneFields 克隆强制重置生命周期/锁定/发布留痕字段(深拷贝 proto.Clone,仅保留业务结构)。
func resetCloneFields(src *questionnaireV1.Questionnaire, isTemplate bool, newName string) *questionnaireV1.Questionnaire {
	// 深拷贝源(避免修改源对象)
	out := proto.Clone(src).(*questionnaireV1.Questionnaire)
	// 业务结构:name 覆盖为新名(description/scoring_rules 随拷贝保留)
	out.Name = trans.Ptr(newName)
	// 溯源:source_id 指向源
	out.SourceId = src.Id
	// 生命周期/锁定/发布留痕强制重置(新副本独立生命周期,无历史答卷快照)
	out.Id = nil
	out.Status = questionnaireV1.QuestionnaireStatus_DRAFT.Enum()
	out.IsTemplate = trans.Ptr(isTemplate)
	out.StructVersion = trans.Ptr(uint32(1))
	// lock_version 必须重置(否则首编辑误判 stale)
	out.LockVersion = trans.Ptr(uint32(0))
	out.PublishedAt = nil
	out.PublishedBy = nil
	out.LockedAt = nil
	out.CreatedAt = nil
	out.CreatedBy = nil
	out.UpdatedAt = nil
	out.UpdatedBy = nil
	return out
}

// cloneOptions 克隆参数对象(满足 ≤4 参数约束;PRD §4.5-4.7)。
type cloneOptions struct {
	srcID      uint32                     // 源问卷 ID
	isTemplate bool                       // 产物是否模板
	sourceType questionnaireV1.SourceType // 溯源类型(COPY/TEMPLATE)
	newName    string                     // 新问卷名
	createdBy  uint32                     // 操作人(审计留痕,0 表未传)
}

// cloneQuestionnaire 深拷贝源(含 items),事务内 FOR UPDATE 源行保证一致快照(READ COMMITTED 竞态守卫)。返回新问卷 ID。
func (s *QuestionnaireService) cloneQuestionnaire(ctx context.Context, opts cloneOptions) (uint32, error) {
	var newID uint32
	// 事务内委派:锁源→连读 items→重置+操作人→落新→批量挂载
	err := data.WithTx(ctx, s.questionnaireRepo.Client(), func(tx *ent.Tx) error {
		var ierr error
		newID, ierr = s.cloneInTx(ctx, tx, opts)
		return ierr
	})
	return newID, err
}

// cloneInTx 事务内执行克隆(锁源→连读 items→落新问卷→批量挂载)。
func (s *QuestionnaireService) cloneInTx(ctx context.Context, tx *ent.Tx, opts cloneOptions) (uint32, error) {
	// 一致快照:锁源 questionnaire 行(FOR UPDATE,防并发编辑致不一致克隆)
	src, err := s.lockCloneSource(ctx, tx, opts.srcID)
	if err != nil {
		return 0, err
	}
	// 连读 items(同事务,锁后读 = 一致快照)
	itemEntities, err := s.readCloneItems(ctx, tx, opts.srcID)
	if err != nil {
		return 0, err
	}
	// 重置字段 + source_type + 操作人,落新问卷
	newID, err := s.createCloneQuestionnaire(ctx, tx, src, opts)
	if err != nil {
		return 0, err
	}
	// 批量挂载 items(同批 problem_id,clean-then-bulk)
	return newID, s.cloneItems(ctx, tx, newID, itemEntities)
}

// readCloneItems 连读源 items(同事务,锁后读 = 一致快照)。
func (s *QuestionnaireService) readCloneItems(ctx context.Context, tx *ent.Tx, srcID uint32) ([]*ent.QuestionnaireItem, error) {
	itemEntities, err := tx.QuestionnaireItem.Query().
		Where(questionnaireitem.QuestionnaireIDEQ(srcID)).
		All(ctx)
	if err != nil {
		return nil, adminV1.ErrorInternalServerError("query source items failed")
	}
	return itemEntities, nil
}

// lockCloneSource 锁源问卷行(FOR UPDATE,READ COMMITTED 一致快照守卫)。
func (s *QuestionnaireService) lockCloneSource(ctx context.Context, tx *ent.Tx, srcID uint32) (*ent.Questionnaire, error) {
	src, err := tx.Questionnaire.Query().
		Where(questionnaire.IDEQ(srcID)).
		ForUpdate().
		Only(ctx)
	if err != nil {
		// 源不存在 → 404;其余 → 500(不吞)
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorNotFound("source questionnaire not found")
		}
		return nil, adminV1.ErrorInternalServerError("lock source failed")
	}
	return src, nil
}

// createCloneQuestionnaire 重置字段 + source_type + 操作人,落新问卷并返回新 ID。
func (s *QuestionnaireService) createCloneQuestionnaire(ctx context.Context, tx *ent.Tx, src *ent.Questionnaire, opts cloneOptions) (uint32, error) {
	// 重置生命周期/锁定/发布留痕 + 业务结构 + 操作人(PRD §4.5)
	dto := resetCloneFields(s.questionnaireRepo.ToDTO(src), opts.isTemplate, opts.newName)
	dto.SourceType = opts.sourceType.Enum()
	if opts.createdBy != 0 {
		dto.CreatedBy = trans.Ptr(opts.createdBy)
	}
	// 落新问卷(复用同一 tx)
	created, err := s.questionnaireRepo.CreateWithTx(ctx, tx, dto)
	if err != nil {
		return 0, err
	}
	return created.ID, nil
}

// cloneItems 批量挂载克隆的 items(同批 problem_id,clean-then-bulk,防 N+1)。
func (s *QuestionnaireService) cloneItems(ctx context.Context, tx *ent.Tx, newID uint32, itemEntities []*ent.QuestionnaireItem) error {
	// 批量转 DTO(一次遍历,禁循环单条查询)
	itemDTOs := make([]*questionnaireV1.QuestionnaireItem, 0, len(itemEntities))
	for _, ie := range itemEntities {
		itemDTOs = append(itemDTOs, s.itemRepo.ToDTO(ie))
	}
	return s.itemRepo.ReplaceItemsByQuestionnaireID(ctx, tx, newID, itemDTOs)
}

// SaveAsTemplate 转存为模板(QUE-05):防刷/幂等 + 锁定态源允许;source_type=COPY;is_template=true。
func (s *QuestionnaireService) SaveAsTemplate(ctx context.Context, req *questionnaireV1.SaveAsTemplateRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Questionnaire-SaveAsTemplate】请求=%s", req.String())
	if req == nil || req.GetSourceId() == 0 {
		return nil, adminV1.ErrorBadRequest("source_id required")
	}
	// 防刷限流 + 幂等去重前置(PRD §5.3;save-as-template 高风险,fail-closed)
	repeat, dk, gErr := s.guard.before(ctx, "save-as-template", tenantKeyFromCtx(ctx), clientRequestIDFromContext(ctx))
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
	// 取操作人(克隆产物审计留痕,PRD §4.5)
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, adminV1.ErrorUnauthorized("missing operator")
	}
	// 取源(校验存在 + 非模板)
	src, err := s.questionnaireRepo.GetOne(ctx, req.GetSourceId())
	if err != nil {
		return nil, err
	}
	if src.IsTemplate {
		return nil, adminV1.ErrorBadRequest("source is already a template")
	}
	// 模板名默认 {源名}_模板
	name := strings.TrimSpace(req.GetName())
	if name == "" {
		name = src.Name + "_模板"
	}
	// 克隆为模板(source_type=COPY)
	if _, err := s.cloneQuestionnaire(ctx, cloneOptions{
		srcID: req.GetSourceId(), isTemplate: true, sourceType: questionnaireV1.SourceType_COPY, newName: name, createdBy: operator.UserId,
	}); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// FromTemplate 基于模板创建(QUE-06):防刷/幂等 + source_type=TEMPLATE;is_template=false。
func (s *QuestionnaireService) FromTemplate(ctx context.Context, req *questionnaireV1.FromTemplateRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Questionnaire-FromTemplate】请求=%s", req.String())
	if req == nil || req.GetTemplateId() == 0 {
		return nil, adminV1.ErrorBadRequest("template_id required")
	}
	// 新问卷名必填
	name := strings.TrimSpace(req.GetName())
	if name == "" {
		return nil, adminV1.ErrorBadRequest("name required")
	}
	// 防刷限流 + 幂等去重前置(PRD §5.3;from-template 高风险,fail-closed)
	repeat, dk, gErr := s.guard.before(ctx, "from-template", tenantKeyFromCtx(ctx), clientRequestIDFromContext(ctx))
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
	// 取操作人(克隆产物审计留痕,PRD §4.6)
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, adminV1.ErrorUnauthorized("missing operator")
	}
	// 校验源是模板(不存在/非模板统一 400 'invalid template',PRD §4.6)
	src, err := s.questionnaireRepo.GetOne(ctx, req.GetTemplateId())
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, adminV1.ErrorBadRequest("invalid template")
		}
		return nil, err
	}
	if !src.IsTemplate {
		return nil, adminV1.ErrorBadRequest("invalid template")
	}
	// 克隆为普通问卷(source_type=TEMPLATE)
	if _, err := s.cloneQuestionnaire(ctx, cloneOptions{
		srcID: req.GetTemplateId(), isTemplate: false, sourceType: questionnaireV1.SourceType_TEMPLATE, newName: name, createdBy: operator.UserId,
	}); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// Copy 复制问卷(QUE-07):防刷/幂等 + 锁定态源允许复制;source_type=COPY;is_template=false。
func (s *QuestionnaireService) Copy(ctx context.Context, req *questionnaireV1.CopyQuestionnaireRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Questionnaire-Copy】请求=%s", req.String())
	if req == nil || req.GetSourceId() == 0 {
		return nil, adminV1.ErrorBadRequest("source_id required")
	}
	// 防刷限流 + 幂等去重前置(PRD §5.3;copy 高风险,fail-closed)
	repeat, dk, gErr := s.guard.before(ctx, "copy", tenantKeyFromCtx(ctx), clientRequestIDFromContext(ctx))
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
	// 取操作人(克隆产物审计留痕,PRD §4.7)
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, adminV1.ErrorUnauthorized("missing operator")
	}
	// 校验源存在
	src, err := s.questionnaireRepo.GetOne(ctx, req.GetSourceId())
	if err != nil {
		return nil, err
	}
	// 副本名默认 {源名}_副本
	name := strings.TrimSpace(req.GetName())
	if name == "" {
		name = src.Name + "_副本"
	}
	// 克隆为普通问卷(source_type=COPY,锁定源允许复制)
	if _, err := s.cloneQuestionnaire(ctx, cloneOptions{
		srcID: req.GetSourceId(), isTemplate: false, sourceType: questionnaireV1.SourceType_COPY, newName: name, createdBy: operator.UserId,
	}); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// canTransition 问卷生命周期合法流转(LOCKED 为终态不可回退,AC-13)。
func canTransition(from, to questionnaireV1.QuestionnaireStatus) bool {
	// 终态 LOCKED 不可流转
	if from == questionnaireV1.QuestionnaireStatus_LOCKED {
		return false
	}
	switch {
	// DRAFT→PUBLISHED(发布)
	case from == questionnaireV1.QuestionnaireStatus_DRAFT && to == questionnaireV1.QuestionnaireStatus_PUBLISHED:
		return true
	// PUBLISHED→DRAFT(撤回)
	case from == questionnaireV1.QuestionnaireStatus_PUBLISHED && to == questionnaireV1.QuestionnaireStatus_DRAFT:
		return true
	// PUBLISHED→LOCKED(首条答卷锁定,由 0011 触发)
	case from == questionnaireV1.QuestionnaireStatus_PUBLISHED && to == questionnaireV1.QuestionnaireStatus_LOCKED:
		return true
	}
	return false
}

// countEnabledItemsInTx 统计问卷挂载中引用到 enabled Problem 的题数(事务内,JOIN 等价两次批量查询)。
func (s *QuestionnaireService) countEnabledItemsInTx(ctx context.Context, tx *ent.Tx, questionnaireID uint32) (int, error) {
	// 查挂载的 problem_id 列表
	items, err := tx.QuestionnaireItem.Query().
		Where(questionnaireitem.QuestionnaireIDEQ(questionnaireID)).
		All(ctx)
	if err != nil {
		return 0, adminV1.ErrorInternalServerError("query items failed")
	}
	if len(items) == 0 {
		return 0, nil
	}
	// 收集 problem_id
	pids := make([]uint32, 0, len(items))
	for _, it := range items {
		pids = append(pids, it.ProblemID)
	}
	// 统计 enabled 的 problem 数(一次 IN 查询,禁循环单条)
	cnt, err := tx.Problem.Query().
		Where(problem.IDIn(pids...), problem.IsEnabledEQ(true)).
		Count(ctx)
	if err != nil {
		return 0, adminV1.ErrorInternalServerError("count enabled problems failed")
	}
	return cnt, nil
}

// isUsed 判断问卷是否已使用(D-06 判定:被场次引用且产生答卷)。
// act_dat_enabled=false → 直接返回 false(不跨表,不抛 500);true → 跨表 EXISTS,失败走熔断器降级。
func (s *QuestionnaireService) isUsed(ctx context.Context, questionnaireID uint32) (bool, error) {
	// 模板守卫前置(模板永不锁定,恒 false)
	dto, err := s.questionnaireRepo.Get(ctx, &questionnaireV1.GetQuestionnaireRequest{
		QueryBy: &questionnaireV1.GetQuestionnaireRequest_Id{Id: questionnaireID},
	})
	if err != nil {
		return false, err
	}
	if dto.GetIsTemplate() {
		return false, nil
	}
	// flag=false → 直接 false(降级,ACT/DAT 未上线)
	if !s.actDatEnabled {
		return false, nil
	}
	// flag=true → 跨表 EXISTS(ACT/DAT 表)
	used, err := s.questionnaireRepo.ExistsUsed(ctx, questionnaireID)
	if err != nil {
		// 熔断:OPEN 期降级为 false(可编辑)+告警;未达阈值 fail-closed 500
		if s.breaker.allowDegraded() {
			s.log.Warnf("ACT/DAT 跨表查询不可用,熔断降级 isUsed=false: %s", err.Error())
			s.breaker.recordFailure()
			return false, nil
		}
		s.breaker.recordFailure()
		return false, adminV1.ErrorInternalServerError("query questionnaire used failed")
	}
	// 查询成功 → 探测成功,熔断器恢复
	s.breaker.recordSuccess()
	return used, nil
}

// Publish 发布问卷(DRAFT→PUBLISHED):防刷/幂等 + 前置校验(模板禁/≥1 enabled 题/428)+ 写留痕 + 幂等(已 PUBLISHED no-op)。
func (s *QuestionnaireService) Publish(ctx context.Context, req *questionnaireV1.PublishQuestionnaireRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Questionnaire-Publish】请求=%s", req.String())
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("id required")
	}
	// 防刷限流 + 幂等去重前置(PRD §5.3;publish 高风险,fail-closed)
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
	err = data.WithTx(ctx, s.questionnaireRepo.Client(), func(tx *ent.Tx) error {
		// 锁行
		q, err := tx.Questionnaire.Query().
			Where(questionnaire.IDEQ(req.GetId())).
			ForUpdate().
			Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return adminV1.ErrorNotFound("questionnaire not found")
			}
			return adminV1.ErrorInternalServerError("lock questionnaire failed")
		}
		// 幂等:已是 PUBLISHED → no-op(不重写 published_at/by)
		if q.Status == questionnaire.StatusPublished {
			return nil
		}
		// 终态守卫
		if q.Status == questionnaire.StatusLocked {
			return adminV1.ErrorConflict("questionnaire is locked")
		}
		// 模板禁发布
		if q.IsTemplate {
			return adminV1.ErrorConflict("cannot publish a template")
		}
		// 前置:≥1 enabled 题(否则 428)
		cnt, err := s.countEnabledItemsInTx(ctx, tx, req.GetId())
		if err != nil {
			return err
		}
		if cnt == 0 {
			return adminV1.ErrorPreconditionRequired("at least one enabled question required to publish")
		}
		// 写发布留痕 + 置 PUBLISHED
		return s.questionnaireRepo.PublishInTx(ctx, tx, req.GetId(), operator.UserId)
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// Unpublish 撤回发布(PUBLISHED→DRAFT):防刷/幂等 + 前置 isUsed==false + 保留 published_at 不清空 + 幂等。
func (s *QuestionnaireService) Unpublish(ctx context.Context, req *questionnaireV1.UnpublishQuestionnaireRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Questionnaire-Unpublish】请求=%s", req.String())
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("id required")
	}
	// 防刷限流 + 幂等去重前置(PRD §5.3;unpublish 高风险,fail-closed)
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
	err = data.WithTx(ctx, s.questionnaireRepo.Client(), func(tx *ent.Tx) error {
		// 锁行
		q, err := tx.Questionnaire.Query().
			Where(questionnaire.IDEQ(req.GetId())).
			ForUpdate().
			Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return adminV1.ErrorNotFound("questionnaire not found")
			}
			return adminV1.ErrorInternalServerError("lock questionnaire failed")
		}
		// 终态守卫
		if q.Status == questionnaire.StatusLocked {
			return adminV1.ErrorConflict("questionnaire is locked")
		}
		// 幂等:已是 DRAFT → no-op
		if q.Status == questionnaire.StatusDraft {
			return nil
		}
		// 前置:isUsed==false(被引用但无答卷亦可撤回;act_dat_enabled=false 时恒 false → 可撤回)
		used, err := s.isUsed(ctx, req.GetId())
		if err != nil {
			return err
		}
		if used {
			return adminV1.ErrorConflict("questionnaire is in use, cannot unpublish")
		}
		// 撤回:status=DRAFT(published_at/published_by 保留作历史留痕)
		return s.questionnaireRepo.UnpublishInTx(ctx, tx, req.GetId())
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// MarkQuestionnairePublished 跨模块 hook(ACT-03 关联问卷时调用):幂等,仅 DRAFT→PUBLISHED;LOCKED 拒;模板守卫。
// 沿用带 viewer 上游 ctx;非 REST 路由暴露(BFF proto 无此 RPC),供 ACT 模块直接 Go 调用。
func (s *QuestionnaireService) MarkQuestionnairePublished(ctx context.Context, req *questionnaireV1.MarkQuestionnairePublishedRequest) (*emptypb.Empty, error) {
	s.log.Infof("【QUE-Questionnaire-MarkPublished】请求=%s", req.String())
	if req == nil || req.GetQuestionnaireId() == 0 {
		return nil, adminV1.ErrorBadRequest("questionnaire_id required")
	}
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, adminV1.ErrorUnauthorized("missing operator")
	}
	var opID uint32
	if operator != nil {
		opID = operator.UserId
	}
	err = data.WithTx(ctx, s.questionnaireRepo.Client(), func(tx *ent.Tx) error {
		// 锁行
		q, err := tx.Questionnaire.Query().
			Where(questionnaire.IDEQ(req.GetQuestionnaireId())).
			ForUpdate().
			Only(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return adminV1.ErrorNotFound("questionnaire not found")
			}
			return adminV1.ErrorInternalServerError("lock questionnaire failed")
		}
		// LOCKED 拒
		if q.Status == questionnaire.StatusLocked {
			return adminV1.ErrorConflict("questionnaire is locked")
		}
		// 幂等:已 PUBLISHED → no-op
		if q.Status == questionnaire.StatusPublished {
			return nil
		}
		// DRAFT + 非模板 → 写发布(WHERE is_template=false AND status=DRAFT 守卫在 repo)
		_, err = s.questionnaireRepo.MarkPublishedInTx(ctx, tx, req.GetQuestionnaireId(), opID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// MarkQuestionnaireUsed 跨模块 hook(DAT 首条答卷后调用):独立 best-effort 事务 + 幂等。
// 关键:在 DAT 答卷主事务提交**之后**的独立事务调用,LOCK 失败不回滚答卷(最终一致由编辑期懒判定兜底)。
func (s *QuestionnaireService) MarkQuestionnaireUsed(ctx context.Context, req *questionnaireV1.MarkQuestionnaireUsedRequest) (*emptypb.Empty, error) {
	s.log.Infof("【QUE-Questionnaire-MarkUsed】请求=%s", req.String())
	if req == nil || req.GetQuestionnaireId() == 0 {
		// 参数非法仍返回成功(best-effort,不阻断答卷)
		return &emptypb.Empty{}, nil
	}
	// 独立事务:UPDATE status=LOCKED WHERE status<>LOCKED AND is_template=false(幂等)
	err := data.WithTx(ctx, s.questionnaireRepo.Client(), func(tx *ent.Tx) error {
		_, err := s.questionnaireRepo.MarkUsedInTx(ctx, tx, req.GetQuestionnaireId())
		return err
	})
	if err != nil {
		// best-effort:LOCK 失败不回滚答卷,记录错误(懒判定兜底)
		s.log.Errorf("MarkQuestionnaireUsed 失败(不回滚答卷,懒判定兜底): %s", err.Error())
	}
	// 无论成功/失败/rows=0(并发幂等)均返回成功(不阻断答卷主流程)
	return &emptypb.Empty{}, nil
}

// GetUsage 使用情况(QUE-09/10):act_dat_enabled=false 返回空 + note;true 批量聚合(失败 500)。
func (s *QuestionnaireService) GetUsage(ctx context.Context, req *questionnaireV1.GetQuestionnaireUsageRequest) (*questionnaireV1.QuestionnaireUsageResponse, error) {
	s.log.Infof("【QUE-Questionnaire-GetUsage】请求=%s", req.String())
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("id required")
	}
	// ACT/DAT 未上线:返回空 usage(各计数字段 nil/0)+ 说明
	if !s.actDatEnabled {
		return &questionnaireV1.QuestionnaireUsageResponse{}, nil
	}
	// flag=true:跨表聚合(场次数/覆盖人数/作答人次/sessions 明细)
	usage, err := s.questionnaireRepo.AggregateUsage(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	return usage, nil
}

// ScoringPreview 计分预览(QUE-11/12):返回 maxPossibleScore(int64) + levels,供校验阈值覆盖。
func (s *QuestionnaireService) ScoringPreview(ctx context.Context, req *questionnaireV1.ScoringPreviewRequest) (*questionnaireV1.ScoringPreviewResponse, error) {
	s.log.Infof("【QUE-Questionnaire-ScoringPreview】请求=%s", req.String())
	if req == nil || req.GetId() == 0 {
		return nil, adminV1.ErrorBadRequest("id required")
	}
	// 取问卷
	q, err := s.questionnaireRepo.GetOne(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	// 解析 scoring_rules(ent 字段 *string,nil 视为空)
	rulesJSON := ""
	if q.ScoringRules != nil {
		rulesJSON = *q.ScoringRules
	}
	cfg, err := parseScoringRules(rulesJSON)
	if err != nil {
		return nil, adminV1.ErrorBadRequest("invalid scoring_rules json")
	}
	// 取挂载 + 批量加载 problems
	items, err := s.itemRepo.ListByQuestionnaireID(ctx, req.GetId())
	if err != nil {
		return nil, err
	}
	resp := &questionnaireV1.ScoringPreviewResponse{}
	// 计分未启用:返回 0 + warning
	if !cfg.Enabled || len(items) == 0 {
		resp.Warning = trans.Ptr("scoring disabled or no items")
		return resp, nil
	}
	// 批量加载 problems(防 N+1)
	pids := make([]uint32, 0, len(items))
	for _, it := range items {
		pids = append(pids, it.GetProblemId())
	}
	probs, err := s.problemRepo.GetByIDs(ctx, pids)
	if err != nil {
		return nil, err
	}
	probMap := make(map[uint32]*questionnaireV1.Problem, len(probs))
	for _, p := range probs {
		probMap[p.GetId()] = p
	}
	// 累加各计分题最大选项得分 × weight
	var scoreables []scoreableItem
	for _, it := range items {
		p := probMap[it.GetProblemId()]
		if p == nil || !isScorableType(p.GetQuestionType()) {
			continue
		}
		scoreables = append(scoreables, scoreableItem{
			MaxOptionScore: maxOptionScore(p.GetOptions()),
			Weight:         parseProblemWeight(p.GetConfig()),
		})
	}
	resp.MaxPossibleScore = trans.Ptr(maxPossibleScore(scoreables))
	// 无计分题 → warning(不阻断保存)
	if len(scoreables) == 0 {
		resp.Warning = trans.Ptr("no scorable questions")
	}
	// 回填 levels(供前端校验阈值覆盖)
	for _, lv := range toScoringLevels(cfg.Levels) {
		level := &questionnaireV1.ScoringLevel{
			Code:     trans.Ptr(lv.Code),
			Name:     trans.Ptr(lv.Name),
			Color:    trans.Ptr(lv.Color),
			Advice:   trans.Ptr(lv.Advice),
			MinScore: trans.Ptr(lv.Min),
		}
		if lv.Max >= 0 {
			level.MaxScore = trans.Ptr(lv.Max)
		}
		resp.Levels = append(resp.Levels, level)
	}
	return resp, nil
}
