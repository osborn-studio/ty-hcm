// 在独立事务中控制同一授准的两个互斥终点，避免凭同一个键追加两种结果。
package data

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0021FinishRace 已写入失败但尚未提交时，另一连接不能再认定为完整交付。
func TestPER0021FinishRace(t *testing.T) {
	f := originals21(t)
	key := f.start(t, 0)
	tx, row := f.lockGrant(t, key)
	if failedView(f.ctx, tx, row) != nil {
		t.Fatal("未能登记中断")
	}
	f.compete(t, tx, func() error { return f.repo.Returned(f.ctx, key) })
}

// TestPER0021AbortRace 反序亦然，不能借旧快照把完整传输标为失败。
func TestPER0021AbortRace(t *testing.T) {
	f := originals21(t)
	key := f.start(t, 0)
	frame, p, err := f.repo.begin(f.ctx, key.Request)
	if err != nil || !frame.canAdvance(f.ctx, p, key.ReadKey, "RETURNED") || frame.append(f.ctx, p, key.ReadKey, "RETURNED") != nil {
		t.Fatal("未能登记传输")
	}
	f.compete(t, frame.Tx, func() error { return f.repo.Failed(f.ctx, key) })
	if f.repo.Shown(f.ctx, key) != nil {
		t.Fatal("错误的中断影响真实传输")
	}
}

// lockGrant 对同一查阅键先取得授准锁，模拟传输结束前的中断。
func (f *fixture21) lockGrant(t *testing.T, key per.ViewTicket) (*ent.Tx, *ent.HcmPerViewLog) {
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	row := baseViews(tx, key.Request.Route).Where(v.ReadKey(key.ReadKey), v.Phase("GRANTED")).ForUpdate().OnlyX(f.ctx)
	return tx, row
}

// compete 另一笔既可立即拒绝也可等提交后重读，但两个阶段不能同时成功。
func (f *fixture21) compete(t *testing.T, tx *ent.Tx, next func() error) {
	t.Helper()
	result := make(chan error, 1)
	go func() { result <- next() }()
	select {
	case err := <-result:
		if tx.Commit() != nil || err == nil {
			t.Fatal("并发传输结果不唯一")
		}
	case <-time.After(200 * time.Millisecond):
		// 已开始排队时先提交首笔，让后来的事务自行复核。
		if tx.Commit() != nil || <-result == nil {
			t.Fatal("等待授准锁后仍按旧快照追加了冲突结果")
		}
	}
	if f.repo.Store.DB.HcmPerViewLog.Query().CountX(f.ctx) != 2 {
		t.Fatal("同一键应仅有一笔传输结论")
	}
}
