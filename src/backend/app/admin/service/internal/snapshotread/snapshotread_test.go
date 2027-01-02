// 只读快照里去掉加锁：做了标记的读取能在只读事务里完成，没做标记的照旧加锁。
package snapshotread_test

import (
	"context"
	"database/sql"
	"os"
	"testing"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/snapshotread"
	"go-wind-admin/pkg/entgo/viewer"
)

// lockedReads 现有代码用过的三种加锁写法，都要能处理。
var lockedReads = map[string]func(context.Context, *ent.Client) error{
	"共享锁": func(ctx context.Context, db *ent.Client) error {
		_, err := db.HcmBook.Query().ForShare().All(ctx)
		return err
	},
	"更新锁": func(ctx context.Context, db *ent.Client) error {
		_, err := db.HcmCase.Query().ForUpdate().IDs(ctx)
		return err
	},
	"自行拼接": func(ctx context.Context, db *ent.Client) error {
		var ids []struct {
			ID int64 `json:"id"` // 编号
		}
		return db.HcmBook.Query().Modify(func(s *entsql.Selector) { s.ForUpdate() }).Select("id").Scan(ctx, &ids)
	},
}

// openSnapshot 新建隔离的测试模式并装上处理，返回客户端和系统上下文。
func openSnapshot(t *testing.T) (*ent.Client, context.Context) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("没有配置本机测试库")
	}
	db, err := localdb.OpenTest(ctx, raw)
	require.NoError(t, err)
	t.Cleanup(db.Close)
	require.NoError(t, db.Client.Schema.Create(ctx))
	snapshotread.Install(db.Client)
	return db.Client, ctx
}

// readOnly 每次单独开一个只读事务，前一次失败不影响后一次。
func readOnly(t *testing.T, ctx context.Context, db *ent.Client, read func(context.Context, *ent.Client) error) error {
	t.Helper()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	return read(ctx, tx.Client())
}

// TestSnapshotReadLocks 三种加锁读取在只读事务里原本会失败，做了标记以后能读完。
func TestSnapshotReadLocks(t *testing.T) {
	db, ctx := openSnapshot(t)
	for name, read := range lockedReads {
		require.ErrorContains(t, readOnly(t, ctx, db, read), "read-only", name)
		require.NoError(t, readOnly(t, snapshotread.With(ctx), db, read), name)
		// 平时的读写事务不受影响，仍然加锁。
		tx, err := db.Tx(ctx)
		require.NoError(t, err)
		require.NoError(t, read(ctx, tx.Client()), name)
		require.NoError(t, tx.Rollback())
	}
}

// TestSnapshotReadWrites 标记只去掉读取的锁，写入仍由数据库拒绝。
func TestSnapshotReadWrites(t *testing.T) {
	db, ctx := openSnapshot(t)
	err := readOnly(t, snapshotread.With(ctx), db, func(ctx context.Context, db *ent.Client) error {
		_, err := db.HcmBook.Delete().Exec(ctx)
		return err
	})
	require.ErrorContains(t, err, "read-only")
	// 没有数据库的装配也不能崩溃。
	snapshotread.Install(nil)
}
