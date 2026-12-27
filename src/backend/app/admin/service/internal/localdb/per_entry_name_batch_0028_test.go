// 同名留证一次读取本核查的展示记录，不随必看件数量增加查询次数。
package localdb

import (
	"context"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"sync/atomic"
	"testing"
)

// TestPER0028BatchViews 批量取本人原件和候选件的授准、返回及已看记录。
func TestPER0028BatchViews(t *testing.T) {
	f := issuedGuard(t)
	q, s, raw := f.originals28(t)
	id := f.copy28(t, s, q, raw)
	a := f.nameAccess28(q, s)
	f.view28(t, a, id)
	docs, err := data.DocketOriginals(f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx))
	require.NoError(t, err)
	f.view28(t, a, docs.Files[0].ID)
	// 从最后一件看完后开始计数，单次核查证明应批量读取全部历史。
	var count atomic.Int32
	f.db.Client.HcmPerViewLog.Intercept(countViews28(&count))
	require.NoError(t, f.write(func(tx *ent.Tx) error { _, err := a.Stamp(f.ctx, tx); return err }))
	require.Equal(t, int32(1), count.Load())
}

// countViews28 只监测本夹具隔离库的查阅记录读取。
func countViews28(n *atomic.Int32) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			n.Add(1)
			return next.Query(ctx, q)
		})
	})
}
