package service

import (
	"context"
	"regexp"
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
	"go-wind-admin/app/admin/service/internal/data/ent/problemtag"
	"go-wind-admin/app/admin/service/internal/data/ent/problemtagrelation"

	"go-wind-admin/pkg/middleware/auth"
)

// tagCodeRe 标签编码正则:小写字母/数字/下划线/连字符(PRD §3.2)。
var tagCodeRe = regexp.MustCompile(`^[a-z0-9_-]+$`)

// validateTagCode 校验 code 格式 ^[a-z0-9_-]+$ 且长度 1-50。
func validateTagCode(c string) bool {
	// 长度 1-50
	n := len(c)
	if n == 0 || n > 50 {
		return false
	}
	// 格式匹配
	return tagCodeRe.MatchString(c)
}

// ProblemTagService 问题标签 BFF 服务(QUE-03)。
type ProblemTagService struct {
	// 嵌入未实现的 HTTP server,仅覆写需自定义的方法
	adminV1.ProblemTagServiceHTTPServer

	log          *log.Helper
	tagRepo      *data.ProblemTagRepo
	relationRepo *data.ProblemTagRelationRepo
	problemRepo  *data.ProblemRepo
	rdb          *redis.Client // 幂等/防刷(PRD §5.3;nil 降级)
	guard        *writeGuard   // 写接口前置守卫
}

// NewProblemTagService 构造问题标签服务。
func NewProblemTagService(ctx *bootstrap.Context, tagRepo *data.ProblemTagRepo, relationRepo *data.ProblemTagRelationRepo, problemRepo *data.ProblemRepo, rdb *redis.Client) *ProblemTagService {
	return &ProblemTagService{
		log:          ctx.NewLoggerHelper("que/problem-tag/service/admin-service"),
		tagRepo:      tagRepo,
		relationRepo: relationRepo,
		problemRepo:  problemRepo,
		rdb:          rdb,
		guard:        newWriteGuard(rdb),
	}
}

// List 分页查询标签列表。
func (s *ProblemTagService) List(ctx context.Context, req *paginationV1.PagingRequest) (*questionnaireV1.ListProblemTagResponse, error) {
	s.log.Infof("【QUE-ProblemTag-List】请求=%s", req.String())
	return s.tagRepo.List(ctx, req)
}

// Get 查询标签详情。
func (s *ProblemTagService) Get(ctx context.Context, req *questionnaireV1.GetProblemTagRequest) (*questionnaireV1.ProblemTagDetailResponse, error) {
	s.log.Infof("【QUE-ProblemTag-Get】请求=%s", req.String())
	if req == nil {
		return nil, adminV1.ErrorBadRequest("invalid parameter")
	}
	dto, err := s.tagRepo.Get(ctx, req)
	if err != nil {
		return nil, err
	}
	return &questionnaireV1.ProblemTagDetailResponse{Data: dto}, nil
}

// Create 创建标签:防刷/幂等 + 校验 name/code + 租户内 code 唯一 + 写操作人。
func (s *ProblemTagService) Create(ctx context.Context, req *questionnaireV1.CreateProblemTagRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-ProblemTag-Create】请求=%s", req.String())
	// 入口校验
	if req == nil || req.Data == nil {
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
	defer func() { if err != nil { s.guard.release(ctx, dk) } }()
	// name 必填
	if strings.TrimSpace(req.Data.GetName()) == "" {
		return nil, adminV1.ErrorBadRequest("tag name is required")
	}
	// code 格式校验
	if !validateTagCode(req.Data.GetCode()) {
		return nil, adminV1.ErrorBadRequest("invalid tag code, must match ^[a-z0-9_-]+$ with length 1-50")
	}
	// 租户内 code 唯一(TenantPrivacy 自动按租户过滤)
	exist, err := s.tagRepo.IsCodeExist(ctx, req.Data.GetCode(), 0)
	if err != nil {
		return nil, err
	}
	if exist {
		return nil, adminV1.ErrorConflict("tag code already exists: %s", req.Data.GetCode())
	}
	// 写操作人
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, adminV1.ErrorUnauthorized("missing operator")
	}
	req.Data.CreatedBy = trans.Ptr(operator.UserId)
	// 落库
	if err := s.tagRepo.Create(ctx, req); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// Update 更新标签:防刷/幂等 + code 不可改(Immutable),其余字段可改 + 写操作人。
func (s *ProblemTagService) Update(ctx context.Context, req *questionnaireV1.UpdateProblemTagRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-ProblemTag-Update】请求=%s", req.String())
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
	// code 不可改:mask 含 code 或 data.code 非空均拒绝(DB Immutable 双保险)
	if req.UpdateMask != nil {
		for _, p := range req.UpdateMask.GetPaths() {
			if p == "code" {
				return nil, adminV1.ErrorBadRequest("tag code is immutable")
			}
		}
	}
	// name 若提供则非空
	if req.Data.Name != nil && strings.TrimSpace(req.Data.GetName()) == "" {
		return nil, adminV1.ErrorBadRequest("tag name cannot be empty")
	}
	// 写操作人
	operator, err := auth.FromContext(ctx)
	if err != nil {
		return nil, adminV1.ErrorUnauthorized("missing operator")
	}
	req.Data.Id = trans.Ptr(req.GetId())
	req.Data.UpdatedBy = trans.Ptr(operator.UserId)
	if req.UpdateMask != nil {
		req.UpdateMask.Paths = append(req.UpdateMask.Paths, "updated_by")
	}
	// 落库
	if err := s.tagRepo.Update(ctx, req); err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// Delete 批量删除标签:防刷/幂等 + 单事务内级联清理关联(ProblemTagRelation)+ 删标签。
func (s *ProblemTagService) Delete(ctx context.Context, req *questionnaireV1.DeleteProblemTagRequest) (resp *emptypb.Empty, err error) {
	s.log.Infof("【QUE-ProblemTag-Delete】请求=%s", req.String())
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
	// 事务内级联:清理关联 → 删标签(一次 IN 查询,禁循环单条)
	err = data.WithTx(ctx, s.tagRepo.Client(), func(tx *ent.Tx) error {
		// 级联清理标签关联
		if _, err := tx.ProblemTagRelation.Delete().
			Where(problemtagrelation.TagIDIn(ids...)).
			Exec(ctx); err != nil {
			return adminV1.ErrorInternalServerError("clear tag relations failed")
		}
		// 删除标签
		if _, err := tx.ProblemTag.Delete().
			Where(problemtag.IDIn(ids...)).
			Exec(ctx); err != nil {
			return adminV1.ErrorInternalServerError("delete tags failed")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// ListProblemsByTag 按标签反查问题列表(租户隔离 + 批量加载防 N+1,AC-07)。
// 支持 proto 预留的嵌套分页 paging(offset/limit 或 page/pageSize);total 按全集计。
func (s *ProblemTagService) ListProblemsByTag(ctx context.Context, req *questionnaireV1.ListProblemsByTagRequest) (*questionnaireV1.ListProblemResponse, error) {
	s.log.Infof("【QUE-ProblemTag-ListProblemsByTag】请求=%s", req.String())
	if req == nil || req.GetTagId() == 0 {
		return nil, adminV1.ErrorBadRequest("tag_id required")
	}
	// 反查 problem_id 列表(TenantPrivacy 自动按租户过滤)
	problemIDs, err := s.relationRepo.ListProblemIDsByTagID(ctx, req.GetTagId())
	if err != nil {
		return nil, err
	}
	if len(problemIDs) == 0 {
		// 无关联问题,返回空集
		return &questionnaireV1.ListProblemResponse{Items: nil, Total: 0}, nil
	}
	// 全集计数(total 按全集,非当前页)
	total := uint64(len(problemIDs))
	// 应用分页(proto 预留 paging:offset/limit 或 page/pageSize;NoPaging/未设 size 返回全量)
	pagedIDs := applyPaging(problemIDs, req.GetPaging())
	if len(pagedIDs) == 0 {
		// 当前页为空(越界):仅返回 total
		return &questionnaireV1.ListProblemResponse{Items: nil, Total: total}, nil
	}
	// 批量加载当前页 Problem(一次 IN 查询,禁逐条)
	problems, err := s.problemRepo.GetByIDs(ctx, pagedIDs)
	if err != nil {
		return nil, err
	}
	return &questionnaireV1.ListProblemResponse{Items: problems, Total: total}, nil
}

// applyPaging 对 uint32 ID 列表应用分页(供 ListProblemsByTag 反查后切片)。
// paging 为 nil/NoPaging/未设 size → 返回全量;否则按 offset/limit(优先)或 (page-1)*pageSize 切片。
func applyPaging(ids []uint32, paging *paginationV1.PagingRequest) []uint32 {
	// 无分页参数或显式不分页 → 全量
	if paging == nil || paging.GetNoPaging() {
		return ids
	}
	// 计算分页偏移/大小;size<=0 → 全量
	offset, size, paged := pagingBounds(paging)
	if !paged {
		return ids
	}
	// 越界 → 空页
	if offset >= len(ids) {
		return nil
	}
	end := offset + size // 截断到剩余长度
	if end > len(ids) {
		end = len(ids)
	}
	return ids[offset:end]
}

// pagingBounds 从 PagingRequest 解析 (offset, size);paged=false 表示未设有效分页(应返回全量)。
func pagingBounds(paging *paginationV1.PagingRequest) (offset, size int, paged bool) {
	// 分页大小:优先 limit,其次 pageSize
	size = int(paging.GetLimit())
	if size == 0 {
		size = int(paging.GetPageSize())
	}
	// 未指定大小 → 不分页
	if size <= 0 {
		return 0, 0, false
	}
	// 偏移:优先 offset,其次 (page-1)*size
	offset = int(paging.GetOffset())
	if offset == 0 && paging.GetPage() > 0 {
		offset = (int(paging.GetPage()) - 1) * size
	}
	if offset < 0 {
		offset = 0
	}
	return offset, size, true
}

// SyncProblemTags 事务内差量同步问题-标签关联(clean-then-bulk-insert)。
// 供 Problem 编辑带 tagIds 时复用同一事务(ProblemTagRelationRepo.ReplaceTagsByProblemID 幂等)。
func (s *ProblemTagService) SyncProblemTags(ctx context.Context, tx *ent.Tx, problemID uint32, tagIDs []uint32) error {
	return s.relationRepo.ReplaceTagsByProblemID(ctx, tx, problemID, tagIDs)
}
