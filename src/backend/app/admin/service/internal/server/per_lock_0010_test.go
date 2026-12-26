// 通过另一连接跳过已锁记录，验证人事事务在写入前已持有相应的企业、原单和事实锁。
package server_test

import (
	"context"
	"sync/atomic"
	"testing"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0010DraftLock 真正修改之前，其他写者不得取得同一原单或修订。
func TestPER0010DraftLock(t *testing.T) {
	m := draftEnv(t)
	d := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	db, ctx := m.db.Client, viewer.NewSystemViewerContext(t.Context())
	var checked atomic.Bool
	db.HcmRevision.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(c context.Context, mu ent.Mutation) (ent.Value, error) {
			// 独立连接只能跳过已由受理事务占有的行。
			skip := sql.WithLockAction(sql.SkipLocked)
			roots := db.HcmCase.Query().ForUpdate(skip).AllX(ctx)
			rows := db.HcmRevision.Query().ForUpdate(skip).AllX(ctx)
			checked.Store(len(roots) == 0 && len(rows) == 0)
			return next.Mutate(c, mu)
		})
	})
	m.reader.call(t, draftPath+"save", draftSave(d, "staffNo", "0007"), 200)
	if !checked.Load() {
		t.Fatal("保存前未锁定原单和修订")
	}
}

// TestPER0010NoteLock 真实备注写入前，另一连接无法取得该人员根。
func TestPER0010NoteLock(t *testing.T) {
	a, spec := liveRoster(t)
	q := noteInput(t, a, spec["arrivalDate"])
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	var locked atomic.Bool
	db.HcmPerPerson.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(c context.Context, mu ent.Mutation) (ent.Value, error) {
			// 先核实当前根已经按授权事务持锁，再放行条件更新。
			rows := db.HcmPerPerson.Query().ForUpdate(sql.WithLockAction(sql.SkipLocked)).AllX(ctx)
			locked.Store(len(rows) == 0)
			return next.Mutate(c, mu)
		})
	})
	a.reader.call(t, rosterPath+"note", q, 200)
	if !locked.Load() {
		t.Fatal("备注写入前未锁定人员根")
	}
}

// TestPER0010LostAndRevoked 实际提交后撤销业务资格，不得用已得到的回执或相同摘要绕开授权。
func TestPER0010LostAndRevoked(t *testing.T) {
	m := draftEnv(t)
	db, ctx := m.db.Client, viewer.NewSystemViewerContext(t.Context())
	injectPER0010Commit(db, func(next ent.Committer) ent.Committer {
		return ent.CommitFunc(func(c context.Context, tx *ent.Tx) error {
			if err := next.Commit(c, tx); err != nil {
				return err
			}
			// 失联后的查询必须重新检查独立的拒绝记录。
			db.HcmDirectGrant.Update().Where(hcmdirectgrant.ItemID("per.entry")).SetEffect("DENY").ExecX(ctx)
			return context.DeadlineExceeded
		})
	})
	q := draftCreate()
	out := m.reader.call(t, draftPath+"create", q, 403)
	if out["revisionId"] != nil || out["data"] != nil {
		t.Fatal("撤权后仍泄露旧受理")
	}
	checkPER0010Draft(t, m, q, true)
}
