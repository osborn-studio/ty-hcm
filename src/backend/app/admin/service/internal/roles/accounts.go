// 账号事务与角色事务共享会话、企业及管理账套的复验顺序。
package roles

import (
	"context"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	// 账号和管理范围由公共控制行锁保护。
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// AccountSnapshot 锁后取得的同一组判定依据。
type AccountSnapshot struct {
	Now   time.Time // 数据库时刻
	Guard int64     // 企业授权版本
}

// AccountOperation 只有通过复核才能在本次事务内执行。
type AccountOperation struct {
	Related         func(context.Context, *ent.Tx) ([]uint32, error)      // 涉及其他办理人时，在取账号锁前和企业锁后分别查全量账号。
	ResolveUsername func(context.Context, *ent.Tx) (string, error)        // 在本次事务内解析实际登录名，避免锁前计划过期。
	Username        string                                                // 仅开户时串行核对跨企业登录名
	TargetID        uint32                                                // 新建时为零
	Write           bool                                                  // 确认时需要排他锁
	Run             func(context.Context, *ent.Tx, AccountSnapshot) error // 业务回调
}

// WithAccounts 预览和确认均要求仍有完整的管理员权限。
func (s *Store) WithAccounts(ctx context.Context, a Actor, op AccountOperation) error {
	return s.TryAccounts(ctx, a, op).BusinessError()
}

// TryAccounts 管理命令若需有限重取，调用方必须核对实际回滚结果。
func (s *Store) TryAccounts(ctx context.Context, a Actor, op AccountOperation) WorkAttempt {
	if !a.Admin || a.BookID < 1 || op.Run == nil {
		return WorkAttempt{Err: ErrForbidden}
	}
	ctx = viewer.WithMember(ctx, a.UserID, a.TenantID)
	return AttemptTransaction(ctx, s.client, func(tx *ent.Tx) error {
		// 互相停用时统一按账号升序，避免先持有自己的读锁再等对方。
		if op.Write {
			if err := lockForChange(ctx, tx, a, op); err != nil {
				return err
			}
		}
		v, err := verifyActor(ctx, tx, a, op.Write)
		if err != nil {
			return err
		}
		return op.Run(ctx, tx, AccountSnapshot{Now: v.now, Guard: v.version})
	})
}

// lockAccounts 只锁企业内相关账号，目标不存在或不可见时交给业务核验。
func lockAccounts(ctx context.Context, tx *ent.Tx, a Actor, targets ...uint32) error {
	idsToLock := append([]uint32{a.UserID}, targets...)
	users := tx.User.Query().Where(user.TenantID(a.TenantID), user.IDIn(idsToLock...))
	ids, err := users.IDs(ctx)
	if err != nil {
		return err
	}
	keys := make([]int64, len(ids))
	for i, id := range ids {
		keys[i] = int64(id)
	}
	_, err = tx.HcmAccountEpoch.Query().Where(hcmaccountepoch.IDIn(keys...)).
		Order(ent.Asc(hcmaccountepoch.FieldID)).Modify(func(q *sql.Selector) {
		// 本地单连接 SQLite 无需行锁。
		if q.Dialect() == dialect.Postgres {
			q.ForUpdate()
		}
	}).All(ctx)
	return err
}

// LockAccount 排他锁住一个账号的代次行，与登录签发、停用、绑定和改密码互斥。账号不存在时返回查询错误。
func LockAccount(ctx context.Context, tx *ent.Tx, userID uint32) (*ent.HcmAccountEpoch, error) {
	return tx.HcmAccountEpoch.Query().Where(hcmaccountepoch.ID(int64(userID))).Modify(func(q *sql.Selector) {
		// 本地单连接 SQLite 无需行锁。
		if q.Dialect() == dialect.Postgres {
			q.ForUpdate()
		}
	}).Only(ctx)
}

// LockDirectory 目录与原账户、分配入口共用账号、跨企业登录名和企业授权锁。
// 锁定只保证串行顺序，调用方仍须按操作类型在锁内重新授权。
func LockDirectory(ctx context.Context, tx *ent.Tx, a Actor, op AccountOperation) error {
	_, err := LockPersonnel(ctx, tx, a, op)
	return err
}

// lockForChange 需要账套权限的原业务流程在企业锁后继续锁定对应账套。
func lockForChange(ctx context.Context, tx *ent.Tx, a Actor, op AccountOperation) error {
	if err := LockDirectory(ctx, tx, a, op); err != nil {
		return err
	}
	_, err := tx.HcmBook.Query().Where(hcmbook.TenantID(int64(a.TenantID)), hcmbook.ID(a.BookID)).Modify(func(q *sql.Selector) {
		if q.Dialect() == dialect.Postgres {
			q.ForUpdate()
		}
	}).Only(ctx)
	if ent.IsNotFound(err) {
		return ErrForbidden
	}
	return err
}

// lockLogin 平台用户名只在企业内有唯一约束。跨企业同名创建须先在事务内串行化。
func lockLogin(ctx context.Context, tx *ent.Tx, tenant uint32, name string) error {
	var held []struct {
		Version int64  // 所在企业版本
		Held    string // 事务锁占位
	}
	return tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(int64(tenant))).Select(hcmtenantguard.FieldVersion).Modify(func(q *sql.Selector) {
		if q.Dialect() != dialect.Postgres {
			return
		}
		q.AppendSelectExprAs(sql.ExprFunc(func(b *sql.Builder) {
			b.WriteString("pg_advisory_xact_lock(hashtextextended(").Arg(name).WriteString(", 0))::text")
		}), "held")
	}).Scan(ctx, &held)
}
