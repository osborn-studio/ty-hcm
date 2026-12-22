// 缺少首个企业行时也要串行开通，同一 PostgreSQL 临时模式或客户库共享固定事务锁。
package provision

import (
	"context"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// lock 即使空库也从常量单行取得事务锁，同时沿用账号服务的登录名锁算法。
func (s *opening) lock(ctx context.Context) error {
	var held []struct {
		Opened string // 当前模式只允许一笔开通建立共享目录
		Login  string // 同名登录账号不得跨企业并发创建
	}
	return s.tx.Tenant.Query().Modify(func(q *sql.Selector) {
		q.Select().From(sql.Select().AppendSelectExpr(sql.Raw("1")).As("scope"))
		q.AppendSelectExprAs(sql.Raw("pg_advisory_xact_lock(hashtextextended(current_schema(), 205963))::text"), "opened")
		q.AppendSelectExprAs(sql.ExprFunc(func(b *sql.Builder) {
			b.WriteString("pg_advisory_xact_lock(hashtextextended(").Arg(s.in.Username).WriteString(", 0))::text")
		}), "login")
	}).Scan(ctx, &held)
}

// vacant 未获核准的存量编号、同名企业和登录名都不自动复用。
func (s *opening) vacant(ctx context.Context) error {
	in := s.in
	exists, err := s.tx.Tenant.Query().Where(tenant.Or(tenant.CodeEqualFold(in.CustomerKey), tenant.NameEqualFold(in.Name))).Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return ErrReview
	}
	return s.freeLogin(ctx)
}

// freeLogin 不跨企业覆盖同名账号的口令或承接成员身份。
func (s *opening) freeLogin(ctx context.Context) error {
	exists, err := s.tx.User.Query().Where(user.Username(s.in.Username)).Exist(ctx)
	if err == nil && exists {
		return ErrReview
	}
	return err
}
