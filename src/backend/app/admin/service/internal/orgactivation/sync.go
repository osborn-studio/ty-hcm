// 首次读取遇到已到期预约时，独立锁定企业及平台控制行进行一次同步。
package orgactivation

import (
	"context"
	"math"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/pkg/entgo/viewer"
)

// Sync 仅接受服务端核实的企业。没有到期项时只执行一次存在性查询。
func Sync(ctx context.Context, db *ent.Client, tenantID uint32) error {
	return SyncChecked(ctx, db, tenantID, nil)
}

// SyncChecked 整合入口在目录投影前还要重验受控任职和核算依据。
func SyncChecked(ctx context.Context, db *ent.Client, tenantID uint32, verify VerifyFacts) error {
	if ctx == nil {
		return ErrConflict
	}
	ctx = viewer.NewSystemViewerContext(ctx)
	pending, err := due(ctx, db, tenantID)
	if err != nil || !pending {
		return err
	}
	return syncDue(ctx, db, tenantID, verify)
}

// syncDue 仅有到期版本的企业才进入独立加锁事务。
func syncDue(ctx context.Context, db *ent.Client, tenantID uint32, verify VerifyFacts) error {
	tx, err := db.Tx(ctx)
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	// 先取得与目录办理一致的锁，再复查真实组织版本。
	q, err := lock(ctx, tx, tenantID)
	if err != nil {
		return err
	}
	q.Verify = verify
	if _, err = Apply(ctx, tx, q); err != nil {
		return err
	}
	return tx.Commit()
}

// lock 加锁顺序始终为企业版本控制行、平台企业，再取核准根与日历。
func lock(ctx context.Context, tx *ent.Tx, id uint32) (Query, error) {
	tid := int64(id)
	_, err := tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(tid)).Modify(exclusive).Only(ctx)
	if err != nil {
		return Query{}, err
	}
	_, err = tx.Tenant.Query().Where(tenant.ID(id), tenant.DeletedAtIsNil(), tenant.StatusEQ(tenant.StatusOn)).Modify(exclusive).Only(ctx)
	if err != nil {
		return Query{}, err
	}
	// 不支持无开通记录或根编号无效的企业。
	p, err := tx.HcmProvision.Query().Where(hcmprovision.TenantID(tid), hcmprovision.State("ACTIVE")).Only(ctx)
	if err != nil {
		return Query{}, err
	}
	if p.RootOrgID < 1 || p.RootOrgID > math.MaxUint32 {
		return Query{}, ErrConflict
	}
	at, err := clock(ctx, tx, tid)
	return Query{TenantID: id, Root: uint32(p.RootOrgID), Zone: p.TimeZone, At: at}, err
}

// exclusive 正式 PostgreSQL 事务对控制行加排他锁。
func exclusive(s *sql.Selector) {
	if s.Dialect() == dialect.Postgres {
		s.ForUpdate()
	}
}

// clock 取锁后数据库时刻，禁止使用较早的事务起始时间。
func clock(ctx context.Context, tx *ent.Tx, tid int64) (time.Time, error) {
	var rows []struct {
		Version int64     // 本企业已锁定版本
		Stamp   time.Time // 数据库时刻
	}
	err := tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(tid)).Select(hcmtenantguard.FieldVersion).
		Modify(func(s *sql.Selector) {
			if s.Dialect() == dialect.Postgres {
				s.AppendSelectAs("clock_timestamp()", "stamp")
			}
		}).Scan(ctx, &rows)
	if err != nil {
		return time.Time{}, err
	}
	if len(rows) != 1 {
		return time.Time{}, ErrConflict
	}
	// SQLite 单连接测试没有 PostgreSQL 实时时钟。
	if rows[0].Stamp.IsZero() {
		return time.Now().UTC(), nil
	}
	return rows[0].Stamp.UTC(), nil
}
