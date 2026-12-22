// 按数据库时钟识别已到期的核准记录，预检不要求启动投影事务。
package orgactivation

import (
	"context"
	"errors"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
)

// 业务错误不透露引用关系或账套明细。
var (
	ErrConflict = errors.New("组织修订待生效或核准依据冲突")
	ErrInUse    = errors.New("组织仍有有效或已预约的关联")
)

// VerifyFacts 在同一锁下按每个停用组织的首个失效日复查业务依据。
type VerifyFacts func(tenant uint32, days map[uint32]string) error

// Query 由已持企业写锁的服务端提供核准日历与数据库时刻。
type Query struct {
	Verify   VerifyFacts // 已接入的业务引用复验
	TenantID uint32      // 企业
	Root     uint32      // 原组织根
	Zone     string      // 企业日历
	At       time.Time   // 锁后数据库时刻
}

// Check 只拦截到期且尚未应用的版本。调用者应在取得写锁后再核对。
func Check(ctx context.Context, db *ent.Client, tenantID uint32) error {
	pending, err := due(ctx, db, tenantID)
	if err != nil {
		return err
	}
	if pending {
		return ErrConflict
	}
	return nil
}

// due 不读取其他企业的任何修订。未到生效时刻的占位不拦截本次操作。
func due(ctx context.Context, db *ent.Client, tenantID uint32) (bool, error) {
	if ctx == nil || db == nil || tenantID == 0 {
		return false, ErrConflict
	}
	return db.HcmOrgVersion.Query().Where(hcmorgversion.TenantID(int64(tenantID)),
		hcmorgversion.AppliedAtIsNil(), func(s *sql.Selector) {
			// PostgreSQL 事务开始可能早于锁释放时刻，需读当前数据库时钟。
			var at any = time.Now().UTC()
			if s.Dialect() == dialect.Postgres {
				at = sql.Expr("clock_timestamp()")
			}
			s.Where(sql.LTE(s.C(hcmorgversion.FieldEffectiveAt), at))
		}).Exist(ctx)
}
