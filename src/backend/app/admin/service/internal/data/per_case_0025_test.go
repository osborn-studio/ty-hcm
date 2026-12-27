// 使用独立账套时区验证当地次日截止，不等待实际收权任务。
package data

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// profilePerson 合成已核根及被合并旧档。
func profilePerson(ctx context.Context, c *ent.Client, key string, canonical *int64) *ent.HcmPerPerson {
	state := "ACTIVE"
	if canonical != nil {
		state = "MERGED"
	}
	return c.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(1).SetPersonKey(key).
		SetPersonNo(key).SetDisplayName("合成同名").SetProofRef("checked").SetState(state).SetNillableCanonicalID(canonical).SaveX(ctx)
}

// profileEmployment 每家公司保留实际雇佣，由账套决定业务日。
func profileEmployment(ctx context.Context, c *ent.Client, person int64, zone string) *ent.HcmPerEmployment {
	b := c.HcmBook.Create().SetTenantID(1).SetName(zone).SetCode(zone).SetTimeZone(zone).SetStatus("ENABLED").SaveX(ctx)
	return c.HcmPerEmployment.Create().SetTenantID(1).SetOriginBookID(b.ID).SetRevisionID(1).SetPersonID(person).
		SetEmploymentNo(zone).SetEmployerKey(zone).SetRelationKind("FULL").SetRelationProof("proof").
		SetLastEventID(1).SetValidFrom(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).SaveX(ctx)
}

// TestPER0025Works 根和别名分属两账。上海已过零点时，另一公司仍处在最后工作日。
func TestPER0025Works(t *testing.T) {
	ctx, c := entryDB(t)
	root := profilePerson(ctx, c, "root", nil)
	alias := profilePerson(ctx, c, "alias", &root.ID)
	first := profileEmployment(ctx, c, root.ID, "Asia/Shanghai")
	other := profileEmployment(ctx, c, alias.ID, "UTC")
	lastDay := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	// 未调度收权，照常按最后工作日阻断。
	c.HcmPerExitCurrent.Create().SetTenantID(1).SetBookID(first.OriginBookID).SetEmploymentID(first.ID).SetRevisionID(7).
		SetApprovalID(8).SetSubmitBindingID(9).SetLastDay(lastDay).SetState("PENDING").ExecX(ctx)
	c.HcmPerEmployment.UpdateOne(other).SetValidUntil(lastDay.AddDate(0, 0, 1)).ExecX(ctx)
	q := ProfileWorkQuery{Tenant: 1, Person: root.ID, At: lastDay.Add(16 * time.Hour)}
	checkWorkTimes(t, ctx, c, q)
}

// checkWorkTimes 以相同 UTC 时点重算两个属地，边界前后不重叠。
func checkWorkTimes(t *testing.T, ctx context.Context, c *ent.Client, q ProfileWorkQuery) {
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	before := q
	before.At = q.At.Add(-time.Microsecond)
	// 分别按各工作所属账套的次日零点核查。
	both, err := LockProfileWorks(ctx, tx, before)
	require.NoError(t, err)
	require.Len(t, both, 2)
	require.Equal(t, q.At, both[0].Until.UTC())
	one, err := LockProfileWorks(ctx, tx, q)
	require.NoError(t, err)
	require.Len(t, one, 1)
	require.Equal(t, "UTC", one[0].Company)
	q.At = q.At.Add(8 * time.Hour)
	none, err := LockProfileWorks(ctx, tx, q)
	require.NoError(t, err)
	require.Empty(t, none)
	require.NoError(t, tx.Rollback())
}
