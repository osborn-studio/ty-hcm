// Package adminscope 实时读取成员以指定角色可管理的账套范围，证据不完整时不放权。
package adminscope

import (
	"context"
	"errors"
	"time"
	_ "time/tzdata" // 内嵌 IANA 时区库，账套时区换算不依赖宿主机是否安装时区数据。

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// 管理域固定结构：规则、资源、动作与范围类型，任何偏离都不放权。
const (
	ruleKey      = "hcm:platform:manage" // 管理规则稳定编号
	resourceCode = "hcm.platform"        // 管理资源
	actionCode   = "manage"              // 管理动作
	scopeKind    = "BOOK"                // 管理范围等于账套本身
	bookEnabled  = "ENABLED"             // 可管理的账套状态

	permissionCode = "hcm:platform:manage" // 平台权限编码
	menuName       = "Hcm"                 // 平台菜单名称
	menuPath       = "/hcm"                // 平台菜单路径
)

// ErrUnavailable 表示读取依赖故障。调用方按服务不可用处理，底层原因经 errors.Is 或 errors.As 取用后写入日志。
var ErrUnavailable = errors.New("管理范围暂不可用")

// Subject 是调用方已核验的身份及当前使用的角色。
type Subject struct {
	TenantID     uint32 // 企业
	UserID       uint32 // 账号
	MembershipID uint32 // 成员
	RoleID       uint32 // 当前使用的角色
}

// Book 是当前可管理的账套及实际最早结束时刻。
type Book struct {
	ID    int64     // 账套标识
	Code  string    // 企业内账套编号
	Name  string    // 展示名
	Until time.Time // 实际最早结束时刻，不含
}

// Active 返回成员以指定角色在核验时刻可管理的启用账套。平台登录、成员和角色由调用方先行核验，
// 本函数只做 HR 扩展的实时核验：证据不完整返回空，依赖故障返回错误。ctx 已含调用方的 viewer 上下文，
// db 可以是事务客户端；本函数不开启新事务，也不写入任何数据。
func Active(ctx context.Context, db *ent.Client, s Subject, at time.Time) ([]Book, error) {
	// 空上下文、空客户端、主体缺项或核验时刻为零时不放权，也不访问数据。
	if ctx == nil || db == nil || !s.complete() || at.IsZero() {
		return []Book{}, nil
	}
	return (&reader{db: db, subject: s, at: at}).run(ctx)
}

// complete 主体的企业、账号、成员和角色都必须由调用方给出。
func (s Subject) complete() bool {
	return s.TenantID != 0 && s.UserID != 0 && s.MembershipID != 0 && s.RoleID != 0
}

// fault 保留底层原因供入口记录日志，对外只暴露固定分类。
type fault struct {
	cause error // 底层失败原因
}

// Error 返回固定的受控文案，不包含底层细节。
func (e *fault) Error() string { return ErrUnavailable.Error() }

// Unwrap 同时暴露受控分类和底层原因。
func (e *fault) Unwrap() []error { return []error{ErrUnavailable, e.cause} }
