// 同一调用方使用统一的会话、目录和权限判定。
package directory

import (
	"context"
	"database/sql"
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/bookopening"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/directorychange"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	"slices"
	"strconv"
	"strings"
)

// Store 仅在显式开启隔离目录时装配通用接口。
type Store struct {
	Books     *bookopening.Store // 企业核算映射及开账授权
	Workspace bool               // 启用整合版，统一承接原平台操作
	db        *ent.Client        // 仓储连接
	auth      *identity.Manager  // 实时身份
	Enabled   bool               // 独立目录实例
}

// New 复用同一登录管理器，不再开第二套会话。
func New(db *ent.Client, auth *identity.Manager, enabled bool) *Store {
	return &Store{db: db, auth: auth, Enabled: enabled}
}

// PersonnelTransaction 在系统视图下开一笔人事事务，调用方负责业务锁与提交结果。
func (s *Store) PersonnelTransaction(ctx context.Context, fn func(context.Context, *ent.Tx) error) error {
	if s == nil || s.db == nil || fn == nil {
		return ErrInvalid
	}
	ctx = viewer.NewSystemViewerContext(ctx)
	return roles.AttemptTransaction(ctx, s.db, func(tx *ent.Tx) error { return fn(ctx, tx) }).Err
}

// Access 返回当前会话可以访问的目录。
func (s *Store) Access(ctx context.Context, a identity.Actor) ([]string, error) {
	if err := s.syncTree(ctx, a.TenantID, a.SelectionEnabled); err != nil {
		return nil, err
	}
	return Codes(viewer.NewSystemViewerContext(ctx), s.db, a)
}

// resourceList 对外开放的目录查询方。
type resourceList func(context.Context, *ent.Client, uint32, *api.DirectoryQuery) (*api.DirectoryList, error)

// readers 仅读取已经接通的通用资源。
var readers = map[string]resourceList{
	"org": listOrgUnits, "position": listPositions, "user": listUsers, "role": listRoles, "permission": listPermissions,
}

// List 通过身份读企业、过滤结果并加载同一快照下的提交版本。
func (s *Store) List(ctx context.Context, token, kind string, q *api.DirectoryQuery) (*api.DirectoryList, error) {
	if err := checkQuery(kind, q); err != nil {
		return nil, err
	}
	ctx = viewer.NewSystemViewerContext(ctx)
	a, err := s.auth.Resolve(ctx, token)
	if err != nil {
		return nil, err
	}
	if err = s.syncTree(ctx, a.TenantID, a.SelectionEnabled); err != nil {
		return nil, err
	}
	// 列表、成员关系和版本必须是同一个读取快照。
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(tx.Rollback)
	return readResource(ctx, tx.Client(), a, resourceRequest{kind, q})
}

// checkQuery 拒绝非法筛选，不降级为查询全部。
func checkQuery(kind string, q *api.DirectoryQuery) error {
	if readers[kind] == nil || q == nil || q.PageSize > 100 || len(q.Keyword) > 256 || strings.ContainsRune(q.Keyword, 0) {
		return ErrInvalid
	}
	statuses := []string{"", "ON", "OFF"}
	if kind == "user" {
		statuses = []string{"", "NORMAL", "DISABLED"}
	}
	if !slices.Contains(statuses, q.Status) {
		return ErrInvalid
	}
	if q.OrgUnitId != 0 && (kind == "role" || kind == "permission") {
		return ErrInvalid
	}
	return nil
}

// resourceRequest 绑定资源类型及过滤项。
type resourceRequest struct {
	kind  string              // 目录名称
	query *api.DirectoryQuery // 查询
}

// readResource 与鉴权共用一次快照。
func readResource(ctx context.Context, db *ent.Client, a identity.Actor, req resourceRequest) (*api.DirectoryList, error) {
	v, codes, err := resolveView(ctx, db, a)
	if err != nil {
		return nil, err
	}
	capability := req.kind
	if capability == "permission" {
		capability = "role"
	}
	if (req.query.OrgUnitId != 0 && !Allowed(codes, "org", false)) || !Allowed(codes, capability, false) {
		return nil, ErrForbidden
	}
	// 按核准目录读取一份业务快照。
	out, err := req.read(ctx, db, a, v)
	if !a.ContextCurrent() {
		return nil, ErrForbidden
	}
	if err != nil {
		return nil, err
	}
	return req.finish(ctx, db, resourceResult{a, codes, out})
}

// read 组织、岗位、用户和角色成员都按本人获准的组织裁剪，权限点按企业读取。
func (req resourceRequest) read(ctx context.Context, db *ent.Client, a identity.Actor, v directoryView) (*api.DirectoryList, error) {
	if req.kind != "org" && req.kind != "position" {
		return req.readPeople(ctx, db, a, v)
	}
	v, err := v.narrow(ctx, db, a)
	if err != nil {
		return nil, err
	}
	// 仅在选账版用户岗位候选中应用生效时段。
	if req.kind == "position" {
		candidates := a.SelectionEnabled && req.query.All && req.query.Status == "ON"
		return positionScope{tenant: a.TenantID, view: v, candidates: candidates}.list(ctx, db, req.query)
	}
	if !v.shared || v.own != nil {
		return v.scopedRows(ctx, db, a, req.query)
	}
	return listOrgUnits(ctx, db, a.TenantID, req.query)
}

// readPeople 有管理资格的人读全企业，其他人只读看得到的用户和角色成员。
func (req resourceRequest) readPeople(ctx context.Context, db *ent.Client, a identity.Actor, v directoryView) (*api.DirectoryList, error) {
	if req.kind == "permission" {
		return listPermissions(ctx, db, a.TenantID, req.query)
	}
	s, err := v.scopeUsers(ctx, db, a)
	if err != nil {
		return nil, err
	}
	if s != nil && req.kind == "user" {
		return s.list(ctx, db, req.query)
	}
	// 角色本身仍按企业列出，只裁剪其中的成员。
	out, err := readers[req.kind](ctx, db, a.TenantID, req.query)
	if err == nil && s != nil {
		err = s.trimMembers(ctx, db, out)
	}
	return out, err
}

// resourceResult 结果处理仍在原始只读事务内完成。
type resourceResult struct {
	actor identity.Actor     // 核准身份
	codes []string           // 当前权限
	rows  *api.DirectoryList // 待脱敏结果
}

// finish 保留原版目录输出语义，先脱敏后读取变更版本。
func (req resourceRequest) finish(ctx context.Context, db *ent.Client, result resourceResult) (*api.DirectoryList, error) {
	a, codes, out := result.actor, result.codes, result.rows
	if req.kind == "permission" {
		return out, nil
	}
	// 旧模式不暴露主岗和备注，保留原有用户目录契约。
	if req.kind == "user" && !a.SelectionEnabled {
		hideBookFields(out.Items)
	}
	redactItems(out.Items, codes)
	return out, loadVersions(ctx, db, out.Items, objectKey{tenant: a.TenantID, kind: req.kind})
}

// redactItems 关联只对拥有相应查看资格的用户可见。
func redactItems(rows []*api.DirectoryItem, codes []string) {
	for _, row := range rows {
		row.Password = ""
		if !Allowed(codes, "role", false) {
			row.RoleIds = nil
		}
		if !Allowed(codes, "user", false) {
			row.MemberIds = nil
			row.LeaderId = 0
			row.LeaderName = ""
		}
		// 组织与岗位按独立权限脱敏，主岗与兼岗同时隐藏。
		if !Allowed(codes, "org", false) {
			row.OrgUnitIds = nil
			row.OrgUnitName = ""
			row.OrgUnitId = 0
		}
		if !Allowed(codes, "position", false) {
			row.PositionIds = nil
			row.PrimaryPositionId = 0
		}
	}
}

// objectKey 版本查找限定到本企业和当前资源。
type objectKey struct {
	tenant uint32 // 主体
	kind   string // 业务表
}

// loadVersions 一次分组查询所有可见记录的版本。首个变更前的旧数据版本为零。
func loadVersions(ctx context.Context, db *ent.Client, rows []*api.DirectoryItem, key objectKey) error {
	if len(rows) == 0 {
		return nil
	}
	ids := directoryIDs(rows)
	revisions, err := directoryRevisions(ctx, db, ids, key)
	if err != nil {
		return err
	}
	for _, r := range rows {
		r.Version = strconv.FormatInt(revisions[r.Id], 10)
	}
	return nil
}

// directoryIDs 收集本次要回读审计版本的记录标识。
func directoryIDs(rows []*api.DirectoryItem) []uint32 {
	ids := make([]uint32, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.Id)
	}
	return ids
}

// directoryRevisions 按企业和资源一次取各记录的最大审计版本。
func directoryRevisions(ctx context.Context, db *ent.Client, ids []uint32, key objectKey) (map[uint32]int64, error) {
	var values []struct {
		ObjectID uint32 `json:"object_id"` // 目标
		Revision int64  `json:"revision"`  // 审计版本
	}
	err := db.DirectoryChange.Query().Where(directorychange.TenantID(key.tenant), directorychange.Resource(key.kind), directorychange.ObjectIDIn(ids...)).
		GroupBy(directorychange.FieldObjectID).Aggregate(ent.As(ent.Max(directorychange.FieldID), "revision")).Scan(ctx, &values)
	if err != nil {
		return nil, err
	}
	revisions := map[uint32]int64{}
	for _, v := range values {
		revisions[v.ObjectID] = v.Revision
	}
	return revisions, nil
}
