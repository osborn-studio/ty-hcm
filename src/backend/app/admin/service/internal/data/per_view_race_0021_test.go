// 在独立事务中控制同一授准的两个互斥终点，避免凭同一个键追加两种结果。
package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0021FinishRace 已写入失败但尚未提交时，另一连接不能再认定为完整交付。
func TestPER0021FinishRace(t *testing.T) {
	f := originals21(t)
	key := f.start(t, 0)
	tx, row := f.lockGrant(t, key)
	defer cleanup.Finish(tx.Rollback)
	if failedView(f.ctx, tx, row) != nil {
		t.Fatal("未能登记中断")
	}
	f.compete(t, tx, func(c context.Context) error { return f.repo.Returned(c, key) })
	f.assertReceipt(t, key, "FAILED")
}

// TestPER0021AbortRace 反序亦然，不能借旧快照把完整传输标为失败。
func TestPER0021AbortRace(t *testing.T) {
	f := originals21(t)
	key := f.start(t, 0)
	frame, p, err := f.repo.begin(f.ctx, key.Request)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(frame.Rollback)
	// 完整返回记录写入后保留首笔事务，直到另一连接实际等待。
	if !frame.canAdvance(f.ctx, p, key.ReadKey, "RETURNED") || frame.append(f.ctx, p, key.ReadKey, "RETURNED") != nil {
		t.Fatal("未能登记传输")
	}
	f.compete(t, frame.Tx, func(c context.Context) error { return f.repo.Failed(c, key) })
	f.assertReceipt(t, key, "RETURNED")
	if f.repo.Shown(f.ctx, key) != nil {
		t.Fatal("错误的中断影响真实传输")
	}
}

// lockGrant 按 Failed 的实际顺序先锁人员，再核实同一查阅键仍可中断。
func (f *fixture21) lockGrant(t *testing.T, key per.ViewTicket) (*ent.Tx, *ent.HcmPerViewLog) {
	t.Helper()
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.repo.Store.lockRequest(f.ctx, tx, viewTarget(key.Request.Route)); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	// 与实际中断相同，先核传输方仍然持有原授准。
	row := abortable(f.ctx, tx, key)
	if row == nil {
		_ = tx.Rollback()
		t.Fatal("无法锁定原授准")
	}
	return tx, row
}

// receiptWaiting21 限本测试模式的统一账号锁，阻塞者必须是当前持锁的事务。
func receiptWaiting21(ctx context.Context, tx *ent.Tx) (bool, error) {
	n, err := tx.HcmTenantGuard.Query().Modify(func(q *sql.Selector) {
		q.SelectExpr(sql.Raw(`CASE WHEN EXISTS (
			SELECT 1 FROM pg_locks AS l
			WHERE l.relation='hcm_account_epoch'::regclass AND l.pid<>pg_backend_pid()
				AND pg_backend_pid()=ANY(pg_blocking_pids(l.pid))
		) THEN 1 ELSE 0 END`))
	}).Int(ctx)
	return n == 1, err
}

// waitReceipt21 仅按数据库证据判定阻塞。提前返回或超时都不能充当锁竞争。
func waitReceipt21(ctx context.Context, tx *ent.Tx, result <-chan error) error {
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		if waiting, err := receiptWaiting21(ctx, tx); err != nil || waiting {
			return err
		}
		// 先行结束即判失败，同时保留第二笔的具体拒绝原因供定位。
		select {
		case early := <-result:
			if early != nil {
				return early
			}
			return errors.New("第二笔未等待首笔即成功")
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// compete 两种传输结论必须在真实锁竞争中互斥。
func (f *fixture21) compete(t *testing.T, tx *ent.Tx, next func(context.Context) error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { defer close(result); result <- next(ctx) }()
	if err := waitReceipt21(ctx, tx, result); err != nil {
		_ = tx.Rollback()
		other := <-result
		t.Fatal("未观察到第二笔等待首笔", err, other)
	}
	// 提交后第二笔只能因已有互斥结论被拒，不能把超时或事务失败当成正确结果。
	t.Log("已从 PostgreSQL 确认第二笔等待当前持锁事务")
	err := tx.Commit()
	other := <-result
	if err != nil || ctx.Err() != nil || !errors.Is(other, errSecret) {
		t.Fatal("争锁后未按已有传输结论拒绝第二笔", err, other, ctx.Err())
	}
}

// assertReceipt 在原键上核实唯一结论，同时保留整库不得追加其他记录的断言。
func (f *fixture21) assertReceipt(t *testing.T, key per.ViewTicket, phase string) {
	t.Helper()
	all := f.repo.Store.DB.HcmPerViewLog.Query()
	if all.Clone().CountX(f.ctx) != 2 {
		t.Fatal("同一键应仅有一笔传输结论")
	}
	route := key.Request.Route
	rows := all.Where(v.TenantID(route.Tenant), v.BookID(route.Book), v.AssetID(key.Request.Asset), v.ReadKey(key.ReadKey)).Order(v.ByID()).AllX(f.ctx)
	if len(rows) != 2 || rows[0].Phase != "GRANTED" || rows[1].Phase != phase || !sameView(rows[1], route) {
		t.Fatal("原授准与唯一传输结论不匹配")
	}
}

// TestPER0021GrantNowait 独立验证同一授准行冲突确实是 PostgreSQL 的 NOWAIT 拒绝。
func TestPER0021GrantNowait(t *testing.T) {
	f := originals21(t)
	key := f.start(t, 0)
	tx, _ := f.lockGrant(t, key)
	defer cleanup.Finish(tx.Rollback)
	ctx, cancel := context.WithTimeout(f.ctx, 5*time.Second)
	defer cancel()
	other, err := f.repo.Store.DB.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup.Finish(other.Rollback)
	// 直接验证授准行自身的非等待语义，与上游人员锁排队的验证分开。
	var state interface{ SQLState() string }
	err = lockViewGrant(ctx, other, key.Request.Route, key.ReadKey)
	if !errors.As(err, &state) || state.SQLState() != "55P03" || ctx.Err() != nil {
		t.Fatal("授准行没有按 NOWAIT 拒绝相同键", err)
	}
}

// TestPER0021ReceiptOrder 两种先后顺序分别在首笔提交后再发第二笔。
func TestPER0021ReceiptOrder(t *testing.T) {
	for _, phase := range []string{"FAILED", "RETURNED"} {
		t.Run(phase, func(t *testing.T) {
			f := originals21(t)
			key := f.start(t, 0)
			first, second := f.repo.Failed, f.repo.Returned
			if phase == "RETURNED" {
				first, second = second, first
			}
			if first(f.ctx, key) != nil || !errors.Is(second(f.ctx, key), errSecret) {
				t.Fatal("串行第二笔未按互斥结论拒绝")
			}
			f.assertReceipt(t, key, phase)
		})
	}
}
