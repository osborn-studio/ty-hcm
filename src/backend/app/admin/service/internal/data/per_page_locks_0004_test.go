// 在真实测试库分别观察查看与查看、查看与清除相遇时的用途行锁。
package data

import (
	"context"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPERPage0004Locks 同一份资料允许两个页面同时核对，清除仍必须等待读取结束。
func TestPERPage0004Locks(t *testing.T) {
	f := fixture56(t)
	f.keep = f.repo.Store.DB.HcmPerRetention.Query().OnlyIDX(f.ctx)
	first := f.pageTx(t)
	require.NoError(t, f.readPageUse(f.ctx, first))
	second := f.pageTx(t)
	ctx, cancel := context.WithTimeout(f.ctx, 2*time.Second)
	defer cancel()
	require.NoError(t, f.readPageUse(ctx, second), "两个页面不能互相阻塞")
	require.NoError(t, second.Commit())
	f.closePageUse(t, first)
}

// pageTx 每次开启独立事务，测试失败也要释放等待链。
func (f *trial56) pageTx(t *testing.T) *ent.Tx {
	t.Helper()
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	return tx
}

// readPageUse 单独核对页面的用途锁，避免密文外层锁掩盖用途锁的问题。
func (f *trial56) readPageUse(ctx context.Context, tx *ent.Tx) error {
	row, err := tx.HcmPerSecret.Get(ctx, f.q.Ref.ID)
	if err != nil {
		return err
	}
	batch, err := f.repo.Store.pageUses(ctx, tx, []*ent.HcmPerSecret{row})
	// 可选列表省略撤用项，按项读取只有取得同一密文及有效用途才算成功。
	if err == nil {
		b, ok := batch[row.ID]
		if !ok {
			_, links := (EntryUnsealQuery{}).groupBatch([]*ent.HcmPerSecret{row})
			_, err = f.repo.Store.Uses.readBatch(ctx, tx, links, sharedPageUses)
			return err
		}
		if b.byID[row.ID] != row || len(b.uses) == 0 {
			return errSecretFault
		}
	}
	return err
}

// closePageUse 清除先等查看完成，随后发起的查看须等清除提交并拒绝已撤用途。
func (f *trial56) closePageUse(t *testing.T, first *ent.Tx) {
	writer, last := f.pageTx(t), f.pageTx(t)
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
	defer cancel()
	go func() { done <- f.withdrawPageUse(ctx, writer) }()
	waitPageLock(t, ctx, first)
	require.NoError(t, first.Commit())
	require.NoError(t, <-done)
	// 清除持锁后再启动读者，验证提交后的用途状态。
	go func() { done <- f.readPageUse(ctx, last) }()
	waitPageLock(t, ctx, writer)
	require.NoError(t, writer.Commit())
	require.ErrorIs(t, <-done, errSecret)
	require.NoError(t, ctx.Err())
	require.NoError(t, last.Rollback())
}

// withdrawPageUse 与清除任务共用排他取行和条件撤用。
func (f *trial56) withdrawPageUse(ctx context.Context, tx *ent.Tx) error {
	ref := f.q.Ref
	rows, err := lockedUses(ctx, tx, ref.Tenant, []int64{ref.ID})
	if err != nil {
		return err
	}
	p := purgeTxn{Tx: tx, key: per.PurgeKey{Tenant: ref.Tenant, ID: ref.ID}, now: time.Now()}
	uses, _ := purgeUses(rows)
	return p.revoke(ctx, uses)
}

// waitPageLock 仅检查当前事务确实阻塞另一事务，不依赖固定等待时间猜测结果。
func waitPageLock(t *testing.T, ctx context.Context, tx *ent.Tx) {
	t.Helper()
	const blocked = "EXISTS (SELECT FROM pg_locks l WHERE NOT l.granted AND pg_backend_pid()=ANY(pg_blocking_pids(l.pid)))"
	require.Eventually(t, func() bool {
		ok, err := tx.HcmPerRetention.Query().Where(func(s *sql.Selector) { s.Where(sql.ExprP(blocked)) }).Exist(ctx)
		return err == nil && ok
	}, 3*time.Second, 10*time.Millisecond)
}
