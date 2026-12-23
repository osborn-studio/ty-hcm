package service

import (
	"context"
	"strconv"
	"strings"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"
	"github.com/tx7do/go-utils/trans"
	"github.com/redis/go-redis/v9"
	"google.golang.org/protobuf/types/known/emptypb"

	paginationV1 "github.com/tx7do/go-crud/api/gen/go/pagination/v1"

	adminV1 "go-wind-admin/api/gen/go/admin/service/v1"
	questionnaireV1 "go-wind-admin/api/gen/go/questionnaire/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/problem"

	"go-wind-admin/pkg/middleware/auth"
)

// 锚点字段集合(被任一问卷引用后不可改,避免污染历史答卷快照)。
var anchorFields = map[string]struct{}{
	"title":         {},
	"options":       {},
	"question_type": {},
}

// isAnchorField 判断字段是否为引用态锚点。
func isAnchorField(f string) bool {
	_, ok := anchorFields[f]
	return ok
}

// maskTouchesAnchor 判断 update_mask 是否触碰任一锚点字段(nil/空放行)。
func maskTouchesAnchor(paths []string) bool {
	for _, p := range paths {
		if isAnchorField(p) {
			return true
		}
	}
	return false
}

// formatUintSlice 将 uint32 切片格式化为逗号分隔字符串(错误信息用)。
func formatUintSlice(ids []uint32) string {
	if len(ids) == 0 {
		return ""
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.FormatUint(uint64(id), 10))
	}
	return strings.Join(parts, ",")
}

// validateProblem 校验问题数据(QUE-02):题型/config.scoring 边界(AC-11)、选择题 options 必填、
// 选项 label/value 必填且 value 同题唯一、score∈[0,100]。
func validateProblem(d *questionnaireV1.Problem) error {
	// 题干必填(DB NotEmpty,提前校验给出清晰错误)
	if strings.TrimSpace(d.GetTitle()) == "" {
		return adminV1.ErrorBadRequest("problem title is required")
	}
	// 题型不得为未指定
	if d.GetQuestionType() == questionnaireV1.QuestionType_QUESTION_TYPE_UNSPECIFIED {
		return adminV1.ErrorBadRequest("question_type is required")
	}
	qType := d.GetQuestionType()
	// config.scoring 边界:非选择题启用计分 → 拒(AC-11);weight 负值 → 拒(§4.11)
	if err := validateProblemScoringConfig(d.GetConfig(), qType); err != nil {
		return adminV1.ErrorBadRequest("%s", err.Error())
	}
	// 非选择题:options 必须为空;选择题:options 必填 + 逐项校验
	if !isScorableType(qType) {
		return rejectOptionsForNonChoice(d.GetOptions())
	}
	return validateChoiceOptions(d.GetOptions())
}

// rejectOptionsForNonChoice 非选择题携带 options → 拒;空 → 放行。
func rejectOptionsForNonChoice(options []*questionnaireV1.ProblemOption) error {
	// 非选择题不应携带 options
	if len(options) > 0 {
		return adminV1.ErrorBadRequest("options only allowed for SINGLE/MULTIPLE question type")
	}
	return nil
}

// validateChoiceOptions 选择题 options 必填 + 逐项校验(label/value/score/同题唯一)。
func validateChoiceOptions(options []*questionnaireV1.ProblemOption) error {
	// 选择题 options 必填(PRD §4.2)
	if len(options) == 0 {
		return adminV1.ErrorBadRequest("options required for SINGLE/MULTIPLE question type")
	}
	// 逐项校验(value 同题唯一靠 seen 累积)
	seen := make(map[string]struct{}, len(options))
	for _, opt := range options {
		if err := validateOption(opt, seen); err != nil {
			return err
		}
	}
	return nil
}

// validateOption 校验单个选项:label/value 必填、value 同题唯一、score∈[0,100]。
func validateOption(opt *questionnaireV1.ProblemOption, seen map[string]struct{}) error {
	// label 必填(PRD §5.4)
	if strings.TrimSpace(opt.GetLabel()) == "" {
		return adminV1.ErrorBadRequest("option label is required")
	}
	// value 必填且同题内唯一
	val := opt.GetValue()
	if val == "" {
		return adminV1.ErrorBadRequest("option value is required")
	}
	if _, ok := seen[val]; ok {
		return adminV1.ErrorBadRequest("duplicate option value: %s", val)
	}
	seen[val] = struct{}{}
	// 选项得分区间 0-100(负值/>100 拒绝,PRD §5.6)
	if score := opt.GetScore(); score < 0 || score > 100 {
		return adminV1.ErrorBadRequest("option score must be in [0,100]")
	}
	return nil
}

// ProblemService 问题库 BFF 服务(QUE-01)。
type ProblemService struct {
	// 嵌入未实现的 HTTP server,仅覆写需自定义的方法
	adminV1.ProblemServiceHTTPServer

	log          *log.Helper
	problemRepo  *data.ProblemRepo
	itemRepo     *data.QuestionnaireItemRepo    // 引用态守卫查挂载
	relationRepo *data.ProblemTagRelationRepo   // 打标签:差量同步问题-标签(QUE-03)
	rdb          *redis.Client                  // 幂等/防刷(PRD §5.3;nil 降级)
	guard        *writeGuard                    // 写接口前置守卫
}

// NewProblemService 构造问题库服务。
func NewProblemService(ctx *bootstrap.Context, problemRepo *data.ProblemRepo, itemRepo *data.QuestionnaireItemRepo, relationRepo *data.ProblemTagRelationRepo, rdb *redis.Client) *ProblemService {
	return &ProblemService{
		log:          ctx.NewLoggerHelper("que/problem/service/admin-service"),
		problemRepo:  problemRepo,
		itemRepo:     itemRepo,
		relationRepo: relationRepo,
		rdb:          rdb,
		guard:        newWriteGuard(rdb),
	}
}

// List 分页查询问题列表(入口日志 + 批量回填标签)。
func (s *ProblemService) List(ctx context.Context, req *paginationV1.PagingRequest) (*questionnaireV1.ListProblemResponse, error) {
	s.log.Infof("【QUE-Problem-List】请求=%s", req.String())
	resp, err := s.problemRepo.List(ctx, req)
	if err != nil {
		return nil, err
	}
	// 批量回填标签(QUE-03,一次 IN 查询防 N+1)
	if err := s.populateTags(ctx, resp.GetItems()); err != nil {
		return nil, err
	}
	return resp, nil
}

// populateTags 批量回填问题标签 ID 映射(防 N+1,QUE-03)。
func (s *ProblemService) populateTags(ctx context.Context, items []*questionnaireV1.Problem) error {
	if len(items) == 0 {
		return nil
	}
	// 收集 problem ID
	ids := make([]uint32, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.GetId())
	}
	// 一次 IN 查询标签映射并回填
	tagMap, err := s.relationRepo.ListTagIDsByProblemIDs(ctx, ids)
	if err != nil {
		return err
	}
	for _, it := range items {
		it.TagIds = tagMap[it.GetId()]
	}
	return nil
}

// Get 查询问题详情。
func (s *ProblemService) Get(ctx context.Context, req *questionnaireV1.GetProblemRequest) (*questionnaireV1.ProblemDetailResponse, error) {
	s.log.Infof("【QUE-Problem-Get】请求=%s", req.String())
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// repo.Get 返回 DTO(支持 view_mask 投影)
	dto, err := s.problemRepo.Get(ctx, req)
	if err != nil {
		return nil, err
	}
	// 回填标签(QUE-03)
	if dto != nil {
		dto.TagIds, err = s.relationRepo.ListTagIDsByProblemID(ctx, req.GetId())
		if err != nil {
			return nil, err
		}
	}
	return &questionnaireV1.ProblemDetailResponse{Data: dto}, nil
}

// Create 创建问题:入口校验 + 防刷/幂等 + 枚举/选项校验 + 写操作人 + 落库。
func (s *ProblemService) Create(ctx context.Context, req *questionnaireV1.CreateProblemRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Problem-Create】请求=%s", req.String())
	// 入口校验
	if req == nil || req.Data == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	// 防刷限流 + 幂等去重前置(PRD §5.3;失败释放占位,仅缓存 2xx)
	repeat, dk, gErr := s.guard.before(ctx, "problems.create", tenantKeyFromCtx(ctx), clientRequestIDFromContext(ctx))
	if gErr != nil {
		return nil, gErr
	}
	if repeat {
		return &emptypb.Empty{}, nil
	}
	defer func() { if err != nil { s.guard.release(ctx, dk) } }()
	// 取操作人
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, adminV1.ErrorUnauthorized("missing operator")
	}
	// 枚举 + 选项校验
	if err := validateProblem(req.Data); err != nil {
		return nil, err
	}
	// 写操作人(UserId 值类型须 trans.Ptr)
	req.Data.CreatedBy = trans.Ptr(operator.UserId)
	// 落库 + 打标签(事务内;CreateInTx 返回自增 ID 供标签同步,QUE-03)
	err = data.WithTx(ctx, s.problemRepo.Client(), func(tx *ent.Tx) error {
		created, err := s.problemRepo.CreateInTx(ctx, tx, req.Data)
		if err != nil {
			return err
		}
		// 打标签:tagIds 非 nil 时差量同步(PRD §4.3)
		if req.Data.TagIds != nil {
			return s.relationRepo.ReplaceTagsByProblemID(ctx, tx, created.ID, req.Data.GetTagIds())
		}
		return nil
	})
	if err != nil {
		s.log.Errorf("创建问题失败: %s", err.Error())
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// Update 更新问题:防刷/幂等 + 引用态守卫(事务内 FOR UPDATE + EXISTS 挂载)+ 锚点字段不可变。
func (s *ProblemService) Update(ctx context.Context, req *questionnaireV1.UpdateProblemRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Problem-Update】请求=%s", req.String())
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
	defer func() { if err != nil { s.guard.release(ctx, dk) } }()
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, adminV1.ErrorUnauthorized("missing operator")
	}
	// 枚举 + 选项校验
	if err := validateProblem(req.Data); err != nil {
		return nil, err
	}
	// 写操作人与 ID
	req.Data.Id = trans.Ptr(req.GetId())
	req.Data.UpdatedBy = trans.Ptr(operator.UserId)
	// mask 非 nil 时追加 updated_by
	if req.UpdateMask != nil {
		req.UpdateMask.Paths = append(req.UpdateMask.Paths, "updated_by")
	}
	// 引用态守卫:事务内 FOR UPDATE Problem 行 + EXISTS 挂载(关闭 TOCTOU,AC-17)
	err = data.WithTx(ctx, s.problemRepo.Client(), func(tx *ent.Tx) error {
		// 锁 Problem 行(防止并发改锚点)
		if _, err := tx.Problem.Query().
			Where(problem.IDEQ(req.GetId())).
			ForUpdate().
			Only(ctx); err != nil {
			if ent.IsNotFound(err) {
				return adminV1.ErrorNotFound("problem not found")
			}
			return adminV1.ErrorInternalServerError("lock problem failed")
		}
		// 查是否被任一问卷挂载
		referenced, qids, err := s.itemRepo.ExistsByProblemID(ctx, req.GetId())
		if err != nil {
			return err
		}
		// 被引用且 mask 缺失或触碰锚点 → 拒(nil mask 视为全量更新,保守拒绝)
		if referenced && (req.UpdateMask == nil || maskTouchesAnchor(req.GetUpdateMask().GetPaths())) {
			return adminV1.ErrorConflict("problem is referenced, anchor fields(title/options/question_type) immutable, referenced by questionnaires: %s", formatUintSlice(qids))
		}
		// 放行更新(事务内,关闭检查-更新窗口)
		if err := s.problemRepo.UpdateWithTx(ctx, tx, req); err != nil {
			return err
		}
		// 打标签:tagIds 非 nil 时差量同步(标签非锚点,被引用亦可改;PRD §4.3)
		if req.Data.TagIds != nil {
			return s.relationRepo.ReplaceTagsByProblemID(ctx, tx, req.GetId(), req.Data.GetTagIds())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// Delete 批量删除问题:防刷/幂等 + 单事务 + FOR UPDATE 所涉行 + 批量 EXISTS 引用,任一被引用整批拒。
func (s *ProblemService) Delete(ctx context.Context, req *questionnaireV1.DeleteProblemRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-Problem-Delete】请求=%s", req.String())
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
	defer func() { if err != nil { s.guard.release(ctx, dk) } }()
	// 原子批量:事务内锁所有行 + 批量查引用(AC-15)
	err = data.WithTx(ctx, s.problemRepo.Client(), func(tx *ent.Tx) error {
		// 锁所涉 Problem 行(关闭批量检查与删除之间的 TOCTOU)
		if _, err := tx.Problem.Query().
			Where(problem.IDIn(ids...)).
			ForUpdate().
			All(ctx); err != nil {
			return adminV1.ErrorInternalServerError("lock problems failed")
		}
		// 批量查被引用的 problem→questionnaireIds 映射(一次 IN 查询,禁循环单条)
		refMap, err := s.itemRepo.FindReferencedMap(ctx, ids)
		if err != nil {
			return err
		}
		// 任一被引用 → 整批拒
		if len(refMap) > 0 {
			// 拼接被引用明细
			var sb strings.Builder
			sb.WriteString("batch delete refused, referenced problems: ")
			first := true
			for pid, qids := range refMap {
				if !first {
					sb.WriteString("; ")
				}
				sb.WriteString("problem=")
				sb.WriteString(strconv.FormatUint(uint64(pid), 10))
				sb.WriteString(" questionnaires=[")
				sb.WriteString(formatUintSlice(qids))
				sb.WriteString("]")
				first = false
			}
			return adminV1.ErrorConflict("%s", sb.String())
		}
		// 全部未被引用 → 提交删除(事务内)
		return s.problemRepo.BatchDeleteWithTx(ctx, tx, ids)
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}
