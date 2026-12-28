// 真实提交多份同名申请，比较单张和多张原单在同事务内的查询批数。
package server_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0028RefreshBatchHTTP 两张同名原单和一张不同名原单共用一批人员、凭据及归并关系。
func TestPER0028RefreshBatchHTTP(t *testing.T) {
	x, _ := startNameEnv28(t, nameCatalog28)
	name := "批量在办申请"
	x.employ0037(t, formalApplicant0037{Name: name})
	docs, store := submittedDockets28(t, x, name)
	var count atomic.Int32
	x.db.Client.Intercept(countNameQueries28(&count))
	single := batchQueries28(t, x, store, docs[:1])
	one := count.Swap(0)
	all := batchQueries28(t, x, store, docs)
	require.Positive(t, one)
	require.Equal(t, one, count.Load())
	require.Equal(t, single[docs[0].ID].Digest(), all[docs[0].ID].Digest())
	require.Len(t, all[docs[1].ID].Rows, 1)
	require.Empty(t, all[docs[2].ID].Rows)
	t.Logf("预载一张与三张均为 %d 次查询", one)
}

// submittedDockets28 由三名独立申请人提交，不能在测试里预写任何核对结论。
func submittedDockets28(t *testing.T, x *formal0037, name string) ([]*ent.HcmPerDocket, data.SecretRepo) {
	t.Helper()
	var docs []*ent.HcmPerDocket
	var store data.SecretRepo
	for i, n := range []string{name, name, "非同名申请人"} {
		x.prepareApplicant0037(t, formalApplicant0037{Name: n}.applicant0037(i+2))
		d := x.register0037(t)
		v := x.fill0037(t, d)
		store = v.store
		docs = append(docs, x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID))
	}
	return docs, store
}

// countNameQueries28 只统计本测试企业中预载时实际执行的 Ent 查询。
func countNameQueries28(n *atomic.Int32) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			n.Add(1)
			return next.Query(ctx, q)
		})
	})
}

// batchQueries28 验证只读批次，事务结束后不产生额外办理记录。
func batchQueries28(t *testing.T, x *formal0037, r data.SecretRepo, docs []*ent.HcmPerDocket) map[int64]perstore.CandidateSet {
	t.Helper()
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	groups, err := r.EntryRefreshSets(x.ctx, tx, docs, time.Now())
	require.NoError(t, tx.Rollback())
	require.NoError(t, err)
	return groups
}
