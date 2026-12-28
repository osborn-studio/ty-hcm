// 归并链复核必须一次批量读取人员快照，不能随链长增加锁内查询。
package data

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0034MergedSubjectBatch 多级旧别名归根只读取一次企业人员快照。
func TestPER0034MergedSubjectBatch(t *testing.T) {
	ctx, c := entryDB(t)
	in := entryFixture(ctx, c)
	old, root := mergedChain23(ctx, c, in)
	var queries atomic.Int32
	c.HcmPerPerson.Intercept(countMergedPersonQueries23(&queries))
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	// 旧别名经过两级归并到达 ACTIVE 保留人。
	ok, err := mergedSubject(ctx, tx, subjectMerge{Tenant: in.Tenant, OldKey: old.PersonKey, NewKey: root.PersonKey})
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, int32(1), queries.Load(), "归并链核验不得逐层查询人员表")
}

// mergedChain23 建立两级归并到 ACTIVE 保留人的合成档案链。
func mergedChain23(ctx context.Context, c *ent.Client, in EntryRegistration) (*ent.HcmPerPerson, *ent.HcmPerPerson) {
	root := c.HcmPerPerson.Create().SetTenantID(int64(in.Tenant)).SetOriginBookID(int64(in.Book)).SetRevisionID(1).
		SetPersonKey("merged-root").SetPersonNo("P100").SetDisplayName("保留人").SetProofRef("active").SetState("ACTIVE").SaveX(ctx)
	// 中间档和旧档都必须由同一次批量快照装载。
	middle := c.HcmPerPerson.Create().SetTenantID(int64(in.Tenant)).SetOriginBookID(int64(in.Book)).SetRevisionID(1).
		SetPersonKey("merged-middle").SetPersonNo("P101").SetDisplayName("中间旧档").SetProofRef("merged").SetState("MERGED").SetCanonicalID(root.ID).SaveX(ctx)
	old := c.HcmPerPerson.Create().SetTenantID(int64(in.Tenant)).SetOriginBookID(int64(in.Book)).SetRevisionID(1).
		SetPersonKey("merged-old").SetPersonNo("P102").SetDisplayName("旧别名").SetProofRef("merged").SetState("MERGED").SetCanonicalID(middle.ID).SaveX(ctx)
	return old, root
}

// countMergedPersonQueries23 统计本次隔离事务中的人员查询次数。
func countMergedPersonQueries23(n *atomic.Int32) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			n.Add(1)
			return next.Query(ctx, q)
		})
	})
}
