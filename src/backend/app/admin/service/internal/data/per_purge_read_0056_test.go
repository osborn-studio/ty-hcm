// 封读和事件即使一起回滚，也不能把仍为 OPEN 的行当成实时准读证明。
package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0056ReadRollback 事件不能写或实际提交前失败均不放行未决件。
func TestPER0056ReadRollback(t *testing.T) {
	for _, stage := range []string{"事件", "提交"} {
		t.Run(stage, func(t *testing.T) {
			f := fixture56(t)
			f.pending = f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx).ID
			f.fail = "CLOSED"
			if stage == "提交" {
				f.repo.Record = abort56
			}
			f.notSealed(t)
			denied19(t, f.ctx, f.repo.Store, f.q)
		})
	}
}

// abort56 失败发生在事件处理完毕之后、数据库实际提交之前。
func abort56(_ context.Context, tx *ent.Tx, _ PurgeEvent) error {
	tx.OnCommit(func(ent.Committer) ent.Committer {
		return ent.CommitFunc(func(context.Context, *ent.Tx) error { return errors.New("synthetic-commit") })
	})
	return nil
}

// TestPER0056ReadPending 暂未调度清除，未决与过期判定优先于行上的未来日期。
func TestPER0056ReadPending(t *testing.T) {
	f := fixture56(t)
	use := f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx)
	if use.DueAt == nil || !time.Now().UTC().Before(*use.DueAt) {
		t.Fatal("合成期限应在未来")
	}
	f.pending = use.ID
	denied19(t, f.ctx, f.repo.Store, f.q)
	f.pending = 0
	denied19(t, f.ctx, f.repo.Store, f.q)
}

// TestPER0056ReadMixed 自己仍有效时，同载体另一份到期且未保全，不等混件告警落库就停读。
func TestPER0056ReadMixed(t *testing.T) {
	f := fixture56(t)
	other := f.second(t)
	f.scope.Mixed = true
	f.fail = "MIXED"
	if _, err := f.repo.Seal(f.ctx, f.q.Ref); err == nil {
		t.Fatal("混件告警应回滚")
	}
	if f.repo.Store.DB.HcmPerRetention.Query().CountX(f.ctx) != 2 {
		t.Fatal("混件用途缺失")
	}
	denied19(t, f.ctx, f.repo.Store, other)
}

// TestPER0056ReadKeep 合法的独立份额仍可读，不可把全部 OPEN 行一律拒绝。
func TestPER0056ReadKeep(t *testing.T) {
	f := fixture56(t)
	f.keep = f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx).ID
	body, err := f.repo.Store.Read(f.ctx, f.q)
	defer clear(body)
	if err != nil || string(body) != "synthetic-private" {
		t.Fatal("正常有效件不可读")
	}
	// 传错用途版本时不可退回静态日期判断。
	f.miss = true
	denied19(t, f.ctx, f.repo.Store, f.q)
}

// TestPER0056ReadUnknown 分类失败或资料归属未核准，不能取得查看凭据。
func TestPER0056ReadUnknown(t *testing.T) {
	f := fixture56(t)
	f.keep = f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx).ID
	f.scope = per.PurgeScope{}
	denied19(t, f.ctx, f.repo.Store, f.q)
}

// TestPER0056ReadMixedWindow 期限结论仍为有效时，混件其余部分已有的绝对截止也不可忽略。
func TestPER0056ReadMixedWindow(t *testing.T) {
	f := fixture56(t)
	first := f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx)
	other := f.second(t)
	f.scope.Mixed = true
	f.repo.Store.Uses.Clock = clock56(PurgeKeep)
	f.repo.Store.DB.HcmPerRetention.UpdateOneID(first.ID).SetUseUntil(time.Now().UTC()).ExecX(f.ctx)
	denied19(t, f.ctx, f.repo.Store, other)
}

// TestPER0056ReadMixedEnd 同一资料未拆清前，另一份更早到期会缩短本次交付窗口。
func TestPER0056ReadMixedEnd(t *testing.T) {
	f := fixture56(t)
	first := f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx)
	other := f.second(t)
	f.scope.Mixed = true
	f.repo.Store.Uses.Clock = clock56(PurgeKeep)
	until := time.Now().UTC().Add(time.Minute).Truncate(time.Microsecond)
	f.repo.Store.DB.HcmPerRetention.UpdateOneID(first.ID).SetDueAt(until).ExecX(f.ctx)
	tx, err := f.repo.Store.DB.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	// 撤用记录尚未落库，返回给交付方的时钟也应反映最早的截止。
	row, err := f.repo.Store.Uses.current(f.ctx, tx, other)
	if tx.Rollback() != nil || err != nil || row.UseUntil == nil || !row.UseUntil.Equal(until) {
		t.Fatal("混件最早截止未覆盖")
	}
}

// TestPER0056PendingReseal 未决件可在维护事务内重封，更新引用后也不能越过拒读。
func TestPER0056PendingReseal(t *testing.T) {
	ctx, old, current := editions19(t)
	q := write19(t, ctx, old, []byte("synthetic-pending"))
	current.Uses.Clock = clock56(PurgePending)
	denied19(t, ctx, current, q)
	q.Ref = rotate19(t, ctx, current, q.Ref)
	denied19(t, ctx, current, q)
	// 证明新引用可用，前面的拒绝源于未决而非密钥或版本错误。
	current.Uses.Clock = clock56(PurgeKeep)
	body, err := current.Read(ctx, q)
	defer clear(body)
	if err != nil || string(body) != "synthetic-pending" {
		t.Fatal("重封后的新引用不能正常验读")
	}
}
