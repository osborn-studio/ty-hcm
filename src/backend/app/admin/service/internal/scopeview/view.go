// Package scopeview 在同一个管理事务内聚合授权配置与影响提示。
package scopeview

import (
	"context"
	"go-wind-admin/app/admin/service/internal/scopelimit"
	"math"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/orgscope"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// Query 由管理入口根据核实的身份和账套构造。
type Query struct {
	BindingID     int64                // 编辑前核对当前人员关联，角色上限查询传零
	TenantID      int64                // 企业
	BookID        int64                // 账套
	RoleID        int64                // 待配置的角色
	MemberID      int64                // 指定的企业成员，零表示查询角色上限
	At            time.Time            // 统一判定时刻
	Catalog       scopecatalog.Catalog // 服务端核准的事项及叶级对象
	Organizations *orgscope.View       // 同一事务加载的组织与账套交集
}

// View 是管理端的配置视图，不代替实际业务鉴权。
type View struct {
	RoleName      string    // 平台角色名
	RoleVersion   int64     // 角色扩展版本
	Items         []Item    // 核准目录中的所有事项
	Assigned      bool      // 指定成员是否有尚未结束的分配
	From          time.Time // 分配生效
	Until         time.Time // 分配截止
	Members       int64     // 仍有有效或预约分配的去重人数
	Rules         int64     // 依赖此角色的审批规则数
	Tasks         int64     // 涉及此角色的未结任务数
	AssignmentIDs []int64   // 受影响的分配编号
}

// Item 只提供本事项内核准的对象标识，保留独立业务日期。
type Item struct {
	ID       string    // 核准事项标识
	GrantID  int64     // 当前授权修订编号
	Until    time.Time // 授权截止
	Limit    []string  // 角色对象上限
	Selected []string  // 本成员明示选择
	Usable   bool      // 有完整业务权限目录且上限非空
	DateFrom string    // 首个业务日
	DateTo   string    // 末个业务日
}

// reader 不持有跨请求缓存。
type reader struct {
	Query                                             // 已核准的输入
	ctx        context.Context                        // 调用方授权上下文
	db         *ent.Client                            // 调用方事务视图
	view       View                                   // 仅在全部查询成功时返回
	limits     map[int64]map[scopelimit.Object]string // 本修订下核准的范围
	assignedAt time.Time                              // 原始分配签发时刻，防止换版时复活已收回的范围
}

// valid 禁止跨目录拼接，转换为平台编号前先检查边界。
func (q Query) valid() bool {
	if q.RoleID <= 0 || q.RoleID > math.MaxUint32 || q.MemberID < 0 || q.MemberID > math.MaxUint32 {
		return false
	}
	return q.TenantID > 0 && q.BookID > 0 && !q.At.IsZero() && q.Catalog.Version != "" &&
		q.TenantID == int64(q.Catalog.TenantID) && q.Catalog.BookID == strconv.FormatInt(q.BookID, 10)
}

// Load 保留单角色读取契约，使用同一套过滤条件。
func Load(ctx context.Context, db *ent.Client, q Query) (View, error) {
	rows, err := LoadBatch(ctx, db, q, []int64{q.RoleID})
	return rows[q.RoleID], err
}

// batch 将多角色共享的条件与各自的读取结果分开。
type batch struct {
	reader                        // 企业、账套和核准目录
	ids         []int64           // 业务角色标识
	platformIDs []uint32          // 已校验的平台角色标识
	entries     map[int64]*reader // 按角色隔离个人范围和影响
}

// LoadBatch 同一账套的任一角色不可办理时，不返回其他角色的配置。
func LoadBatch(ctx context.Context, db *ent.Client, q Query, ids []int64) (map[int64]View, error) {
	if db == nil || len(ids) == 0 {
		return nil, roles.ErrInvalid
	}
	b := batch{reader: reader{Query: q, ctx: ctx, db: db}, ids: ids, entries: make(map[int64]*reader, len(ids))}
	// 逐个初始化读取条件，数据库操作按整批处理。
	for _, id := range ids {
		q.RoleID = id
		if !q.valid() || b.entries[id] != nil {
			return nil, roles.ErrInvalid
		}
		b.entries[id] = &reader{Query: q, ctx: ctx, db: db}
		b.platformIDs = append(b.platformIDs, uint32(id))
	}
	return b.load()
}

// load 按角色状态、授权、成员和依赖顺序一次读全。
func (b *batch) load() (map[int64]View, error) {
	if err := b.loadRoles(); err != nil {
		return nil, err
	}
	if err := b.items(); err != nil {
		return nil, err
	}
	if err := b.members(); err != nil {
		return nil, err
	}
	if err := b.dependencies(); err != nil {
		return nil, err
	}
	// 任一读取失败时均不会拼接部分结果。
	out := make(map[int64]View, len(b.ids))
	for id, r := range b.entries {
		out[id] = r.view
	}
	return out, nil
}

// loadRoles 同时检查平台角色与企业扩展，不接受管理预设。
func (b *batch) loadRoles() error {
	rows, err := b.db.Role.Query().Where(role.IDIn(b.platformIDs...), role.TenantID(uint32(b.TenantID)), role.TypeEQ(role.TypeTenant),
		role.NameNEQ(""), role.CodeNEQ(""), role.CodeNEQ("platform:admin"), role.DeletedAtIsNil(), role.StatusEQ(role.StatusOn)).All(b.ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(b.ids) {
		return roles.ErrNotFound
	}
	for _, row := range rows {
		b.entries[int64(row.ID)].view.RoleName = *row.Name
	}
	return b.loadProfiles()
}

// loadProfiles 企业扩展必须是当前企业已启用、未归档的配置。
func (b *batch) loadProfiles() error {
	profiles, err := b.db.HcmRoleProfile.Query().Where(hcmroleprofile.IDIn(b.ids...), hcmroleprofile.TenantID(b.TenantID),
		hcmroleprofile.KindIn("CUSTOM", "PRESET"), hcmroleprofile.State("ENABLED"), hcmroleprofile.ArchivedAtIsNil()).All(b.ctx)
	if err != nil {
		return err
	}
	if len(profiles) != len(b.ids) {
		return roles.ErrNotFound
	}
	for _, p := range profiles {
		b.entries[p.ID].view.RoleVersion = p.Version
	}
	return nil
}
