// Package roles 负责企业角色的生命周期、预览及其授权引用。
package roles

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"sync"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	_ "go-wind-admin/app/admin/service/internal/data/ent/runtime"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// 业务错误由调用方转换为统一服务错误。
var (
	ErrConflict  = errors.New("角色配置已变化或名称重复，请重新预览")
	ErrForbidden = errors.New("无角色管理权限")
	ErrInvalid   = errors.New("角色输入或状态不合法")
	ErrNotFound  = errors.New("未找到有权操作的角色")
)

// Actor 来自验证过的调用上下文，不允许使用请求正文指定。
type Actor struct {
	RequireShared    bool // 企业角色入口需管理全部已启用账套及完整组织树。
	SelectionEnabled bool // 仅整合模式启用选账。
	Choice           interface {
		Current(int64) bool // 仅本次登录的当前选择有效。
		Revision() uint64   // 预览绑定登录与账套切换代次。
	}
	BookID       int64  // 当前账套，无选择时为零。
	Epoch        int64  // 已由会话验证的账号失效版本。
	TenantID     uint32 // 企业
	UserID       uint32 // 账号
	MembershipID uint32 // 成员
	Admin        bool   // 服务端已核准管理权限
}

// Filter 为企业列表参数。
type Filter struct {
	Page     uint32 // 页码
	PageSize uint32 // 每页行数
	Query    string // 名称或编码
}

// Row 为管理端可见的角色版本。
type Row struct {
	ID          uint32 `json:"id"`          // 角色稳定标识
	Name        string `json:"name"`        // 显示名称
	Code        string `json:"code"`        // 稳定编码
	Description string `json:"description"` // 职责说明
	Kind        string `json:"kind"`        // 预设或自定义
	State       string `json:"state"`       // 业务状态
	Version     int64  `json:"version"`     // 配置版本
}

// Store 仅缓存本机未提交的预览摘要，已受理操作始终以数据库为准。
type Store struct {
	client   *ent.Client          // 统一客户端
	mu       sync.Mutex           // 并发预览
	previews map[string]time.Time // 摘要及失效时刻
}

// New 注入已建立连接的平台客户端。
func New(client *ent.Client) *Store {
	return &Store{client: client, previews: make(map[string]time.Time)}
}

// inTx 确保同一次业务写入、审计和请求受理在同一事务内提交。
func (s *Store) inTx(ctx context.Context, fn func(*ent.Tx) error) error {
	tx, err := s.client.Tx(ctx)
	// 事务不可用时立即返回。
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	// 任一写入失败即回滚事务。
	if err = fn(tx); err != nil {
		return businessError(err)
	}
	return businessError(tx.Commit())
}

// businessError 将访问范围内的约束冲突与缺失对象映射为业务错误。
func businessError(err error) error {
	// 将数据库约束冲突转换为可提示的错误。
	if ent.IsConstraintError(err) {
		return ErrConflict
	}
	// 对不可见及缺失的对象统一返回。
	if ent.IsNotFound(err) {
		return ErrNotFound
	}
	return err
}

// snapshot 记录在同一事务内确定的调用依据。
type snapshot struct {
	epoch   int64     // 账号失效版本
	version int64     // 企业授权版本
	now     time.Time // 锁内核验时刻
}

// verifyActor 先锁账号失效行，再锁企业控制行，随后读取同一核验时刻。
func verifyActor(ctx context.Context, tx *ent.Tx, a Actor, write bool) (snapshot, error) {
	var v snapshot
	// 拒绝缺失成员或企业的身份。
	if !a.Admin || a.UserID == 0 || a.TenantID == 0 || a.MembershipID == 0 {
		return v, ErrForbidden
	}
	var err error
	v.epoch, err = requestEpoch(ctx, tx, a)
	// 缺少账号依据时终止。
	if err != nil {
		return v, err
	}
	v.version, err = guard(ctx, tx, a.TenantID, write)
	// 控制行不可用时拒绝办理。
	if err != nil {
		return v, err
	}
	v.now, err = readTime(ctx, tx, a.TenantID)
	// 时刻无法确认时不判断分配有效性。
	if err != nil {
		return v, err
	}
	return v, a.verifyAccess(ctx, tx, v.now)
}

// verifyAccess 在锁内核验本次入口需要的企业预设和当前管理身份。
func (a Actor) verifyAccess(ctx context.Context, tx *ent.Tx, now time.Time) error {
	if a.RequireShared {
		if err := VerifyPresets(ctx, tx, a.TenantID); err != nil {
			return err
		}
	}
	return verifyMembership(ctx, tx.Client(), a, now)
}

// requestEpoch 不得将换绑或撤权前发起的请求移交给另一个身份。
func requestEpoch(ctx context.Context, tx *ent.Tx, a Actor) (int64, error) {
	current, err := epoch(ctx, tx, a.UserID)
	// 无法核对当前版本时不继续。
	if err != nil {
		return 0, err
	}
	if a.Epoch < 1 || a.Epoch != current {
		return 0, ErrForbidden
	}
	return current, nil
}

// epoch 账号换绑、停用需与请求授权读取互斥。
func epoch(ctx context.Context, tx *ent.Tx, userID uint32) (int64, error) {
	e, err := tx.HcmAccountEpoch.Query().Where(hcmaccountepoch.ID(int64(userID))).Modify(func(s *sql.Selector) {
		// PostgreSQL 对账号失效行加共享锁。
		if s.Dialect() == dialect.Postgres {
			s.ForShare()
		}
	}).Only(ctx)
	// 无法读取当前绑定版本时不使用旧值。
	if err != nil {
		return 0, err
	}
	return e.Version, nil
}

// selectTime 生产 PostgreSQL 使用当前数据库时钟。
func selectTime(s *sql.Selector) {
	// 时钟取值在拿到企业锁之后。
	if s.Dialect() == dialect.Postgres {
		s.AppendSelectAs("clock_timestamp()", "stamp")
	}
}

// CurrentTime 供其他核准路径取得同一事务内控制行加锁后的数据库核权时刻。
func CurrentTime(ctx context.Context, tx *ent.Tx, tid uint32) (time.Time, error) {
	return readTime(ctx, tx, tid)
}

// readTime 取控制行加锁后的数据库时间，内存 SQLite 沿用进程时钟。
func readTime(ctx context.Context, tx *ent.Tx, tid uint32) (time.Time, error) {
	var rows []struct {
		Version int64     // 控制版本
		Stamp   time.Time // 数据库核验时刻
	}
	err := tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(int64(tid))).Select(hcmtenantguard.FieldVersion).
		Modify(selectTime).Scan(ctx, &rows)
	// 数据库查询失败不得退回本地时钟。
	if err != nil {
		return time.Time{}, err
	}
	// 控制行缺失时无法验证授权。
	if len(rows) != 1 {
		return time.Time{}, ErrForbidden
	}
	// SQLite 用例使用进程时钟。
	if rows[0].Stamp.IsZero() {
		return time.Now(), nil
	}
	return rows[0].Stamp, nil
}

// requireActive 拒绝任何缺失或无法确认的身份。
func requireActive(ok bool, err error) error {
	// 区分数据库故障与无权访问。
	if err != nil {
		return err
	}
	// 缺少有效关联时拒绝管理操作。
	if !ok {
		return ErrForbidden
	}
	return nil
}

// verifyMembership 校验账号、企业和成员，防止解绑后继续使用旧身份。
func verifyMembership(ctx context.Context, db *ent.Client, a Actor, now time.Time) error {
	err := requireActive(db.Tenant.Query().Where(tenant.ID(a.TenantID), tenant.StatusEQ("ON"), tenant.DeletedAtIsNil(),
		tenant.Or(tenant.ExpiredAtIsNil(), tenant.ExpiredAtGT(now))).Exist(ctx))
	// 企业不可用时停止。
	if err != nil {
		return err
	}
	err = requireActive(db.User.Query().Where(user.ID(a.UserID), user.TenantID(a.TenantID), user.StatusEQ("NORMAL"), user.DeletedAtIsNil(),
		user.Or(user.LockedUntilIsNil(), user.LockedUntilLTE(now))).Exist(ctx))
	// 停用账号不得继续配置。
	if err != nil {
		return err
	}
	err = requireActive(db.Membership.Query().Where(membership.ID(a.MembershipID), membership.TenantID(a.TenantID),
		membership.UserID(a.UserID), membership.DeletedAtIsNil(), membership.StatusEQ("ACTIVE"),
		membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(now)),
		membership.Or(membership.EndAtIsNil(), membership.EndAtGT(now))).Exist(ctx))
	// 已结束的成员关系无管理权限。
	if err != nil {
		return err
	}
	return verifyAdmin(ctx, db, a, now)
}

// verifyAdmin 平台管理员关联与本企业受保护的预设角色须同时有效。
func verifyAdmin(ctx context.Context, db *ent.Client, a Actor, now time.Time) error {
	id, err := db.Role.Query().Where(role.TenantID(a.TenantID), role.IsProtectedEQ(true), role.TypeEQ(role.TypeTenant),
		role.Code("platform:admin"), role.StatusEQ(role.StatusOn), role.DeletedAtIsNil()).OnlyID(ctx)
	// 保护角色缺失时禁止办理。
	if ent.IsNotFound(err) {
		return ErrForbidden
	}
	// 管理员角色不唯一时拒绝放行。
	if err != nil {
		return err
	}
	err = requireActive(db.HcmRoleProfile.Query().Where(hcmroleprofile.TenantID(int64(a.TenantID)),
		hcmroleprofile.ID(int64(id)), hcmroleprofile.Kind("PRESET"), hcmroleprofile.State("ENABLED"), hcmroleprofile.ArchivedAtIsNil()).Exist(ctx))
	// 管理员扩展停用时禁止继续。
	if err != nil {
		return err
	}
	check := adminCheck{actor: a, roleID: id}
	if err = check.link(ctx, db, now); err != nil {
		return err
	}
	return verifyBook(ctx, db, check, now)
}

// link 在锁后时刻核对当前成员到受保护角色的关联。
func (c adminCheck) link(ctx context.Context, db *ent.Client, now time.Time) error {
	a := c.actor
	return requireActive(db.MembershipRole.Query().Where(membershiprole.RoleID(c.roleID), membershiprole.TenantID(a.TenantID),
		membershiprole.MembershipID(a.MembershipID), membershiprole.DeletedAtIsNil(), membershiprole.StatusEQ(membershiprole.StatusActive),
		membershiprole.Or(membershiprole.StartAtIsNil(), membershiprole.StartAtLTE(now)),
		membershiprole.Or(membershiprole.EndAtIsNil(), membershiprole.EndAtGT(now))).Exist(ctx))

}

// guard 获取企业授权快照，PostgreSQL 通过控制行串行化变更。
func guard(ctx context.Context, tx *ent.Tx, id uint32, write bool) (int64, error) {
	query := tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(int64(id)))
	row, err := query.Modify(func(q *sql.Selector) {
		// SQLite 单连接用例不附加锁子句。
		if q.Dialect() != dialect.Postgres {
			return
		}
		// 变更取排他锁，查询及预览共享读取。
		if write {
			q.ForUpdate()
		} else {
			q.ForShare()
		}
	}).Only(ctx)
	// 加锁失败时不读取旧快照。
	if err != nil {
		return 0, err
	}
	return row.Version, nil
}

// adminCheck 来自平台关联和经过验证的账号。
type adminCheck struct {
	actor  Actor  // 当前成员
	roleID uint32 // 受保护角色
}

// verifyBook 与会话管理共享判定，锁后不依赖旧授权缓存。
func verifyBook(ctx context.Context, db *ent.Client, c adminCheck, now time.Time) error {
	a := c.actor
	subject := adminscope.Subject{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, RoleID: c.roleID}
	books, err := adminscope.Active(ctx, db, subject, now)
	// 查证失败时不可降级使用平台角色。
	if err != nil {
		return err
	}
	if !a.permitted(books) {
		return ErrForbidden
	}
	// 企业共用角色只能由管理全部账套的初始账套管理员办理。
	if a.RequireShared {
		return a.verifyShared(ctx, db, books, now)
	}
	return nil
}

// permitted 整合模式在锁内同时复验会话选择与该账套的实际管理资格。
func (a Actor) permitted(books []adminscope.Book) bool {
	if !a.SelectionEnabled {
		return len(books) == 1 && books[0].ID == a.BookID
	}
	if a.Choice == nil || !a.Choice.Current(a.BookID) {
		return false
	}
	for _, book := range books {
		if book.ID == a.BookID {
			return true
		}
	}
	return false
}
