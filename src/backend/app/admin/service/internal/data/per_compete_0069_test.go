// 在独立企业的隔离库验证末号与末编的真实锁等待次序。
package data

import (
	"context"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0069Reserve 将先后换成不同的原单，两份业务单必须同时处在办理中。
func TestPER0069Reserve(t *testing.T) {
	for _, first := range []int64{2, 3} {
		for _, pair := range [][2]string{{"ENTRY", "ENTRY"}, {"ENTRY", "TRANSFER"}, {"TRANSFER", "TRANSFER"}} {
			t.Run(pair[0]+pair[1], func(t *testing.T) { number69(t, first, pair) })
		}
		t.Run("Seat", func(t *testing.T) { capacity69(t, first) })
	}
}

// number69 同公司明确只有 J99999 可用，送审不创建永久号主。
func number69(t *testing.T, first int64, pair [2]string) {
	c := prepareNumbers(t, 99998)
	run := func(ctx context.Context, id int64) error {
		return reserveNumber(ctx, c, newApplication(id, pair[id-2]))
	}
	require.ErrorIs(t, compete69(t, c, first, run), perstore.ErrNumberOverflow)
	h := c.HcmPerNumberHold.Query().OnlyX(t.Context())
	require.Equal(t, first, h.CaseID)
	require.Equal(t, "RESERVED", h.State)
	require.EqualValues(t, 1, h.AcceptSeq)
	require.Nil(t, h.OwnerID)
	assertNotIssued(t, c, 99999)
}

// capacity69 号额可容两人，但编制只能容一人。后到者须整笔回滚号额。
func capacity69(t *testing.T, first int64) {
	c, db := seatDatabase(t, 99997)
	seedFollowup(t, db, seatSources)
	run := func(ctx context.Context, id int64) error {
		return holdSeat(ctx, c, newSeatOrder(id))
	}
	require.ErrorIs(t, compete69(t, c, first, run), orgfacts.ErrConflict)
	require.Equal(t, first, c.HcmPerNumberHold.Query().OnlyX(t.Context()).RevisionID)
	assertSeatWinner(t, c)
	reloadSeatGuard(t, db)
}

// compete69 保持原单编号不变，只交换进入企业锁的顺序。
func compete69(t *testing.T, c *ent.Client, first int64, run func(context.Context, int64) error) error {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	require.NoError(t, lockStaffTenant(ctx, tx, 1))
	// 两方都必须在该事务的阻塞链中，不能以碰巧的请求返回顺序推断。
	left, right := make(chan error, 1), make(chan error, 1)
	go func() { left <- run(ctx, first) }()
	require.Eventually(t, func() bool { return waiting69(ctx, tx) }, 5*time.Second, 5*time.Millisecond)
	go func() { right <- run(ctx, 5-first) }()
	require.Eventually(t, func() bool { return waiters56(ctx, tx) }, 5*time.Second, 5*time.Millisecond)
	require.NoError(t, tx.Commit())
	require.NoError(t, <-left)
	return <-right
}

// waiting69 仅识别当前事务阻塞的企业行，其他隔离模式的排队不能算入。
func waiting69(ctx context.Context, tx *ent.Tx) bool {
	n, err := tx.HcmTenantGuard.Query().Modify(func(q *sql.Selector) {
		q.SelectExpr(sql.Raw(`(SELECT count(DISTINCT pid) FROM pg_locks
WHERE relation='hcm_tenant_guard'::regclass AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`))
	}).Int(ctx)
	return err == nil && n == 1
}
