// 需要区分提交失联与实际回滚的调用方在平台账号锁内单次办理。
package roles

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// WorkAttempt 保存本次事务的真实结果，不能据业务错误推断回滚成功。
type WorkAttempt struct {
	Err           error // 业务或数据库错误，保留驱动分类。
	RolledBack    bool  // 仅显式回滚成功时设置。
	CommitUnknown bool  // 已尝试提交，未收到确认。
}

// TryWork 复用选账及锁内时钟，不把未明提交转换为可直接重试的约束错误。
func (s *Store) TryWork(ctx context.Context, a Actor, op AccountOperation) WorkAttempt {
	ctx = viewer.WithMember(ctx, a.UserID, a.TenantID)
	return AttemptTransaction(ctx, s.client, func(tx *ent.Tx) error {
		return boundWork(ctx, tx, a, op)
	})
}

// AttemptTransaction 由外层决定是否重取。回调只做同库变更，不自行提交或回滚。
func AttemptTransaction(ctx context.Context, db *ent.Client, fn func(*ent.Tx) error) WorkAttempt {
	tx, err := db.Tx(ctx)
	// 建立失败时尚无可核验的事务。
	if err != nil {
		return WorkAttempt{Err: err}
	}
	defer cleanup.Finish(tx.Rollback)
	// 业务失败时必须核实回滚本身是否成功。
	if err = fn(tx); err != nil {
		undo := tx.Rollback()
		if undo != nil {
			return WorkAttempt{Err: errors.Join(err, undo)}
		}
		return WorkAttempt{Err: err, RolledBack: true}
	}
	// 即使驱动报了死锁或序列化错误，也不能据此推定未提交。
	err = tx.Commit()
	return WorkAttempt{Err: err, CommitUnknown: err != nil}
}

// ErrWorkSetChanged 只表示锁内发现先前的依赖集合已改变，调用方不能在原事务补锁。
var ErrWorkSetChanged = errors.New("办理依赖已变化，须重新取锁")

// boundWork 先发现绑定键，再按账号、企业、当前绑定的顺序锁定并复核。
func boundWork(ctx context.Context, tx *ent.Tx, a Actor, op AccountOperation) error {
	if !validWork(a, op) || !op.Write {
		return ErrForbidden
	}
	before, err := workBinding(viewer.NewSystemViewerContext(ctx), tx, a.UserID, false)
	if err != nil {
		return err
	}
	// 业务回调只能使用锁后的身份，成功取得绑定锁后再读取权限。
	op = verifyWorkBinding(a, op, before)
	return lockedWork(ctx, tx, a, op)
}

// verifyWorkBinding 重验账号、企业锁之后的绑定，成功才执行业务。
func verifyWorkBinding(a Actor, op AccountOperation, before *ent.HcmPersonBinding) AccountOperation {
	run := op.Run
	op.Run = func(c context.Context, t *ent.Tx, v AccountSnapshot) error {
		current, err := workBinding(c, t, a.UserID, true)
		if err != nil {
			return err
		}
		// 换绑至相同自然人也不能沿用旧代次。
		if current.ID != before.ID || current.Version != before.Version || current.PersonKey != before.PersonKey {
			return ErrWorkSetChanged
		}
		return run(c, t, v)
	}
	return op
}

// ErrWorkBinding 表示当前登录无法作为已核验人员访问业务对象。
var ErrWorkBinding = errors.Join(ErrForbidden, errors.New("无有效办理绑定"))

// workBinding 同一账号只能有一个尚未结束的真实绑定，时效由锁内业务复验。
func workBinding(ctx context.Context, tx *ent.Tx, user uint32, lock bool) (*ent.HcmPersonBinding, error) {
	q := tx.HcmPersonBinding.Query().Where(b.UserID(int64(user)), b.EndedAtIsNil()).Order(ent.Asc(b.FieldID))
	// 发现阶段不持锁，防止抢在平台账号锁之前。
	if lock {
		q.ForUpdate()
	}
	row, err := q.Only(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, ErrWorkBinding
	}
	return row, err
}

// Retryable 仅已确认整笔回滚的锁集合变化、死锁和序列化失败可以从头重来。
func (a WorkAttempt) Retryable() bool {
	if !a.RolledBack || a.CommitUnknown {
		return false
	}
	if errors.Is(a.Err, ErrWorkSetChanged) {
		return true
	}
	var code interface{ SQLState() string }
	return errors.As(a.Err, &code) && (code.SQLState() == "40P01" || code.SQLState() == "40001")
}

// RetryLimit 同一命令最多重做两次，不能按失败类型单独计数。
const RetryLimit = 2

// BusinessError 只在完成回滚分类后才转换存储错误，避免丢失 SQLSTATE。
func (a WorkAttempt) BusinessError() error { return businessError(a.Err) }
