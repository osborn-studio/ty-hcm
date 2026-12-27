// 现行工资卡按人员和业务日取唯一在用版本，详情与恢复共用同一读取。
package data

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// cardCurrents9 写入首版整卡并在其后一小时换上第二版，返回两个生效时刻。
func cardCurrents9(t *testing.T, ctx context.Context, c *ent.Client) (time.Time, time.Time) {
	t.Helper()
	first, next := profileChange(ctx, c, "CARD"), profileChange(ctx, c, "CARD")
	// 整卡只接受独立修订，首版和第二版各用一个。
	rev1, rev2 := int64(1), int64(2)
	first.Revision, next.Revision = &rev1, &rev2
	old := firstProfile(t, ctx, c, first)
	next.Revision, next.Previous, next.Expected = first.Revision, old.ID, old.Version
	next.At, next.Command = first.At.Add(time.Hour), first.Command+1
	next.Secret = profileSecret(ctx, c, next)
	firstProfile(t, ctx, c, next)
	return first.At, next.At
}

// TestPERCurrentCard 业务日边界前后各取一版，失败时不回退到旧版。
func TestPERCurrentCard(t *testing.T) {
	ctx, c := entryDB(t)
	from, change := cardCurrents9(t, ctx, c)
	old, err := CurrentCard(ctx, c, CardQuery{Tenant: 1, Person: 11, At: from.Add(30 * time.Minute)})
	require.NoError(t, err)
	require.Equal(t, int64(1), old.Edition)
	now, err := CurrentCard(ctx, c, CardQuery{Tenant: 1, Person: 11, At: change})
	require.NoError(t, err)
	require.Equal(t, int64(2), now.Edition)
	require.NotEqual(t, old.Secret, now.Secret)
	// 首版生效前和别的人员都没有现行卡。
	_, err = CurrentCard(ctx, c, CardQuery{Tenant: 1, Person: 11, At: from.Add(-time.Second)})
	require.ErrorIs(t, err, roles.ErrNotFound)
	_, err = CurrentCard(ctx, c, CardQuery{Tenant: 1, Person: 12, At: change})
	require.ErrorIs(t, err, roles.ErrNotFound)
}
