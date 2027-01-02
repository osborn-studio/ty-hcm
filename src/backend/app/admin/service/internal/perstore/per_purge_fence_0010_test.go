// 外置资料互斥与封止证明，只用合成对象键。
package perstore

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/per"
)

// TestPurgeFence 持锁时另一方等到截止，放开后可以取得，其他企业不受影响。
func TestPurgeFence(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	key := per.PurgeKey{Tenant: 1, ID: 7, UID: "synthetic", Item: "ASSET", Epoch: 1}
	err := WithPurgeObject(t.Context(), key, func(context.Context) error {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		other := key
		other.Tenant = 2
		require.NoError(t, WithPurgeObject(ctx, other, func(context.Context) error { return nil }))
		// 回调的错误原样传回，锁照常放开。
		return assert.AnError
	})
	require.ErrorIs(t, err, assert.AnError)
	entered := false
	require.NoError(t, WithPurgeObject(t.Context(), key, func(context.Context) error { entered = true; return nil }))
	require.True(t, entered)
}

// TestPurgeFenceBusy 同一企业的第二方在截止前拿不到锁，不执行回调。
func TestPurgeFenceBusy(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	key := per.PurgeKey{Tenant: 1, ID: 7, UID: "synthetic", Item: "ASSET", Epoch: 1}
	require.NoError(t, WithPurgeObject(t.Context(), key, func(context.Context) error {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		next := key
		next.ID = 8
		err := WithPurgeObject(ctx, next, func(context.Context) error { t.Error("不应进入"); return nil })
		require.ErrorIs(t, err, context.DeadlineExceeded)
		return nil
	}))
}

// TestPurgeClosed 只有正持有同一件的锁时才证明原请求已终止。
func TestPurgeClosed(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	key := per.PurgeKey{Tenant: 1, ID: 7, UID: "synthetic", Item: "ASSET", Epoch: 1}
	check := per.PurgeOrder{Key: key, Action: per.PurgeCheck}
	closed, err := PurgeClosed(t.Context(), check)
	require.NoError(t, err)
	require.False(t, closed)
	require.NoError(t, WithPurgeObject(t.Context(), key, func(ctx context.Context) error {
		closed, err := PurgeClosed(ctx, check)
		require.NoError(t, err)
		require.True(t, closed)
		// 别的资料、首次投递都不适用。
		other := check
		other.Key.ID = 8
		closed, err = PurgeClosed(ctx, other)
		require.NoError(t, err)
		require.False(t, closed)
		closed, err = PurgeClosed(ctx, per.PurgeOrder{Key: key, Action: per.PurgeSend})
		require.NoError(t, err)
		require.False(t, closed)
		return nil
	}))
}

// TestPurgeFenceNoRoot 没有材料目录时不能当作已经取得互斥。
func TestPurgeFenceNoRoot(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", "")
	require.NoError(t, os.Unsetenv("PLAT_PER_MATERIAL_DIR"))
	key := per.PurgeKey{Tenant: 1, ID: 7, UID: "synthetic", Item: "ASSET", Epoch: 1}
	require.Error(t, WithPurgeObject(t.Context(), key, func(context.Context) error { t.Error("不应进入"); return nil }))
}
