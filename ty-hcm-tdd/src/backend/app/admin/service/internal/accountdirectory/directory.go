// Package accountdirectory 提供已获权管理人的企业账号只读目录。
package accountdirectory

import (
	"context"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// 目录输入及不可见对象使用稳定的业务错误分类。
var (
	ErrInvalid  = errors.New("账号目录输入或范围不合法")
	ErrNotFound = errors.New("账号不存在或不在当前管理范围")
)

// Scope 是调用方已经核验的企业、账套和统一快照时刻。
type Scope struct {
	Shared   bool      `json:"-"`        // 仅由服务端核准当前企业全部启用账套的可管资格。
	TenantID uint32    `json:"tenantId"` // 企业标识
	BookID   int64     `json:"bookId"`   // 管理账套标识
	At       time.Time `json:"at"`       // 统一核验时刻
}

// Filter 是账号目录的筛选和分页参数。
type Filter struct {
	Page     uint32 `json:"page"`     // 页码，默认一页
	PageSize uint32 `json:"pageSize"` // 每页行数，默认二十
	RoleID   uint32 `json:"roleId"`   // 平台角色标识
	Query    string `json:"query"`    // 登录名或姓名片段
	Status   string `json:"status"`   // NORMAL 或 DISABLED
}

// Row 只包含管理端获准查看的账号目录字段。
type Row struct {
	ID           uint32     `json:"id"`           // 账号标识
	MembershipID uint32     `json:"membershipId"` // 企业成员标识
	Username     string     `json:"username"`     // 登录名
	Realname     string     `json:"realname"`     // 真实姓名
	Status       string     `json:"status"`       // 账号状态
	PersonKey    string     `json:"personKey"`    // 当前自然人键
	Epoch        int64      `json:"epoch"`        // 账号失效版本
	BindingID    int64      `json:"bindingId"`    // 当前绑定标识
	Assignments  int64      `json:"assignments"`  // 当前及预约分配数
	Delegations  int64      `json:"delegations"`  // 当前及预约委托双方总数
	StartAt      *time.Time `json:"startAt"`      // 成员生效时刻
	EndAt        *time.Time `json:"endAt"`        // 成员结束时刻
	BoundAt      *time.Time `json:"boundAt"`      // 当前绑定时刻
	Roles        []string   `json:"roles"`        // 当前有效角色名称
}

// request 聚合一次列表或详情读取的内部参数。
type request struct {
	scope  Scope  // 已核验目录范围
	filter Filter // 筛选与分页
	userID uint32 // 可选单账号标识
}

// List 在同一调用方快照中过滤、计数、分页并批量装配账号。
func List(ctx context.Context, db *ent.Client, scope Scope, f Filter) ([]Row, int64, error) {
	// 共享资格仅供指定账号的身份变更预览，禁止借此批量枚举。
	scope.Shared = false
	return list(ctx, db, request{scope: scope, filter: f})
}

// One 默认沿用单账列表范围，已核准的共享管理人可预览跨账套清理影响。
func One(ctx context.Context, db *ent.Client, scope Scope, userID uint32) (Row, error) {
	// 零值不是合法平台账号标识。
	if userID == 0 {
		return Row{}, ErrInvalid
	}
	rows, _, err := list(ctx, db, request{scope: scope, filter: Filter{Page: 1, PageSize: 1}, userID: userID})
	// 底层读取和业务校验错误均交给调用方分类。
	if err != nil {
		return Row{}, err
	}
	// 不可见与不存在统一处理，避免泄露跨范围账号。
	if len(rows) != 1 {
		return Row{}, ErrNotFound
	}
	return rows[0], nil
}

// list 共用列表与详情的授权过滤和详情装配。
func list(ctx context.Context, db *ent.Client, req request) ([]Row, int64, error) {
	f, err := checked(db, req.scope, req.filter)
	// 输入不合法时不访问业务数据。
	if err != nil {
		return nil, 0, err
	}
	q, err := baseQuery(ctx, db, req)
	// 范围或查询失败时不返回部分结果。
	if err != nil {
		return nil, 0, err
	}
	users, total, err := readPage(ctx, q, f)
	// 计数或分页失败时不装配详情。
	if err != nil {
		return nil, 0, err
	}
	rows, err := buildRows(ctx, db, req.scope, users)
	return rows, total, err
}

// checked 校验公开输入并应用稳定分页默认值。
func checked(db *ent.Client, scope Scope, f Filter) (Filter, error) {
	// 缺少客户端、企业、账套或快照时刻均不能查询。
	if db == nil || scope.TenantID == 0 || scope.BookID <= 0 || scope.At.IsZero() {
		return f, ErrInvalid
	}
	// 状态只接受契约允许的两个已核准值。
	if f.Status != "" && f.Status != string(user.StatusNormal) && f.Status != string(user.StatusDisabled) {
		return f, ErrInvalid
	}
	// 单页行数不得超过一百。
	if f.PageSize > 100 {
		return f, ErrInvalid
	}
	// 页码缺省时从第一页开始。
	if f.Page == 0 {
		f.Page = 1
	}
	// 每页行数缺省时使用二十。
	if f.PageSize == 0 {
		f.PageSize = 20
	}
	return f, nil
}
