// 用真实私有目录和事务提交回调模拟删除成功但回执丢失。
package data

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0056Physical 外删后事务失败，重读删除中状态只查原物理对象。
func TestPER0056Physical(t *testing.T) {
	f := fixture56(t)
	area := t.TempDir()
	t.Setenv("PLAT_PER_MATERIAL_DIR", area)
	raw := *f.row().Cipher
	key := f.external(t)
	file := filepath.Join(area, *f.row().ObjectKey)
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	f.sendOnce(t, key)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("未物理删除")
	}
	// 重启后从原定位查证，完成第一次有效回执。
	f.fail = ""
	f.reconcile(t, key)
}

// sendOnce 独立会话已确认意图提交后模拟外删成功但回执登记失败。
func (f *trial56) sendOnce(t *testing.T, key per.PurgeKey) {
	o, err := f.repo.Prepare(f.ctx, key)
	if err != nil || f.repo.BeforeSend(f.ctx, o) != nil {
		t.Fatal("投递未核准")
	}
	result, err := (perstore.PurgeObjects{}).Erase(f.ctx, o)
	if err != nil || result != per.PurgeAbsent {
		t.Fatal("物理删除失败")
	}
	f.fail = "PURGED"
	if f.repo.Confirm(f.ctx, o, result) == nil || f.row().EraseState != "DELETING" {
		t.Fatal("失败不保留投递现场")
	}
}

// reconcile 让库内回执实际提交，再中断调用者收取结果。
func (f *trial56) reconcile(t *testing.T, key per.PurgeKey) {
	o, err := f.repo.Prepare(f.ctx, key)
	if err != nil || o.Action != per.PurgeCheck {
		t.Fatal("重试再次发送")
	}
	result, err := (perstore.PurgeObjects{}).Probe(f.ctx, o)
	if err != nil || result != per.PurgeAbsent {
		t.Fatal("查证失败")
	}
	receipts := 0
	f.repo.Record = func(ctx context.Context, tx *ent.Tx, e PurgeEvent) error {
		if err := f.record(ctx, tx, e); err != nil {
			return err
		}
		return lostCommit56(&receipts)(ctx, tx, e)
	}
	if f.repo.Confirm(f.ctx, o, result) == nil {
		t.Fatal("未能模拟提交回执失联")
	}
	// 即使上次结果失联，重试也不能再次记账。
	done, err := f.repo.Prepare(f.ctx, key)
	if err != nil || done.Action != per.PurgeDone || receipts != 1 || f.row().ObjectKey != nil {
		t.Fatal("重复或遗漏回执")
	}
}

// lostCommit56 故障发生在实际提交后，不得依赖内存中的成功标记。
func lostCommit56(receipts *int) func(context.Context, *ent.Tx, PurgeEvent) error {
	return func(_ context.Context, tx *ent.Tx, e PurgeEvent) error {
		if e.Stage != "PURGED" {
			return errors.New("synthetic-stage")
		}
		tx.OnCommit(func(next ent.Committer) ent.Committer {
			return ent.CommitFunc(func(ctx context.Context, tx *ent.Tx) error {
				if err := next.Commit(ctx, tx); err != nil {
					return err
				}
				// 只有真实提交成功才计入。
				(*receipts)++
				return errors.New("synthetic-lost")
			})
		})
		return nil
	}
}
