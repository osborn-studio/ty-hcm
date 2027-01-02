package agenttoken

import (
	"context"
	"database/sql"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/throttle"
)

// 令牌本身的固定规则，数值来自设计第 4.2 节。
const (
	tokenMark  = "oshrm_pat_"     // 令牌的开头，便于从文件和日志里查漏。
	tokenLimit = 5                // 每人最多几个有效的。
	dayLimit   = 90               // 最长有效天数。
	touchEvery = 10 * time.Minute // 最后使用时间最多多久写一次。
)

// 三条次数限制。
var (
	startRule = throttle.Rule{Limit: 10, Window: time.Minute} // 同一地址发起登录。
	strayRule = throttle.Rule{Limit: 20, Window: time.Minute} // 同一地址的无效令牌。
	useRule   = throttle.Rule{Limit: 60, Window: time.Minute} // 同一个令牌。
)

// Setup 启动时定下的情况。
type Setup struct {
	Installed bool             // 库里有没有令牌表
	Open      bool             // 总开关
	Now       func() time.Time // 服务器时间，不填用系统时间
}

// Service 个人令牌的全部办理。总开关关闭时仍可查看和撤销。
type Service struct {
	Setup
	db     *ent.Client       // 与平台其他入口相同的数据源
	auth   *identity.Manager // 与网页登录共用的身份核对
	logins *logins           // 进行中的登录
	starts *throttle.Limiter // 发起登录的次数
	strays *throttle.Limiter // 无效令牌的次数
	uses   *throttle.Limiter // 每个令牌的次数
}

// New 每个进程建立一份。
func New(db *ent.Client, auth *identity.Manager, in Setup) *Service {
	if in.Now == nil {
		in.Now = time.Now
	}
	return &Service{Setup: in, db: db, auth: auth, logins: newLogins(in.Now),
		starts: throttle.New(startRule, in.Now), strays: throttle.New(strayRule, in.Now), uses: throttle.New(useRule, in.Now)}
}

// Enabled 总开关开了并且有令牌表。没有装配时也算关闭。
func (s *Service) Enabled() bool { return s != nil && s.Open && s.Installed }

// Installed 库里有没有令牌表。旧结构没有升级时缺这张表，此时只能关闭，不能影响其他功能。没有连接时也算没有。
func Installed(ctx context.Context, db *sql.DB) (ok bool, err error) {
	if db == nil {
		return false, nil
	}
	// 按服务自己的查找路径认表，查不到时不报错。
	err = db.QueryRowContext(ctx, "SELECT to_regclass('hcm_agent_token') IS NOT NULL").Scan(&ok)
	return ok, err
}
