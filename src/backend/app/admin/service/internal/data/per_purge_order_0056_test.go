// 以本例封闭事务为根核对 PostgreSQL 实际锁等待链，另固定串行的两种先后顺序。
package data

import (
	"context"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// waiters56 两次访问使用同一账号，一方可先等账号行，再由另一方等企业控制行。
func waiters56(ctx context.Context, tx *ent.Tx) bool {
	const chain = `(WITH RECURSIVE blocked(pid) AS (
 SELECT pg_backend_pid()
 UNION SELECT l.pid FROM pg_locks l JOIN blocked b ON b.pid = ANY(pg_blocking_pids(l.pid))
 WHERE NOT l.granted AND l.pid IS NOT NULL
 ) SELECT count(*) FROM blocked WHERE pid<>pg_backend_pid())=2`
	rows, err := tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(1)).Modify(func(q *sql.Selector) {
		q.Where(sql.ExprP(chain))
	}).All(ctx)
	return err == nil && len(rows) == 1
}

// TestPER0056ReadBeforeSeal 余块及复制都已完成后才变更事实并封闭。
func TestPER0056ReadBeforeSeal(t *testing.T) {
	f := attachment56(t)
	part, err := f.repo.Store.DownloadChunk(f.ctx, f.q, perstore.ChunkSize)
	defer clear(part)
	if err != nil || len(part) == 0 || f.copy56() != nil {
		t.Fatal("先完成的合法读取或复制被拒绝", err)
	}
	f.change55(t, time.Date(2025, 8, 30, 0, 0, 0, 0, time.UTC))
	f.seal(t)
	f.reject56(t)
}

// TestPER0056SealBeforeRead 先封闭再恢复工作，即使计期允许保留也不得重开旧件。
func TestPER0056SealBeforeRead(t *testing.T) {
	f := attachment56(t)
	f.change55(t, time.Date(2025, 8, 30, 0, 0, 0, 0, time.UTC))
	f.seal(t)
	f.change55(t, time.Time{})
	f.reject56(t)
}
