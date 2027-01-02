// 在职名单的模板标记和入职标记必须解析到相同的有效根。
package directory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER58OpeningRoots 合并前两种标记指向同一人可以复用，跨根冲突必须停止。
func TestPER58OpeningRoots(t *testing.T) {
	ctx, db := data60(t)
	root, alias := seedOpeningIdentity60(t, ctx, db)
	tx, err := db.Tx(ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	q := data.OpeningFactQuery{Tenant: 1, At: time.Now().UTC()}
	mark := func(p *ent.HcmPerPerson, kind string) {
		tx.HcmPerIdentifier.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(p.RevisionID).SetPersonID(p.ID).
			SetKind("VERIFIED").SetNamespace(kind).SetSourceKey("verify").SetValueKey(kind + "-marker").
			SetValidFrom(q.At.AddDate(0, 0, -1)).SetProofRef("核准凭据").ExecX(ctx)
	}
	// 只认证件标记，别名回到有效根。
	mark(root, "ID")
	mark(alias, "CN_ID")
	markers := map[string]string{"ID-marker": "ID", "CN_ID-marker": "CN_ID"}
	owner, err := q.OpeningDocumentOwner(ctx, tx, markers)
	require.NoError(t, err)
	require.Equal(t, root.ID, owner.ID)
	tx.HcmPerPerson.UpdateOneID(alias.ID).ClearCanonicalID().SetState("ACTIVE").ExecX(ctx)
	_, err = q.OpeningDocumentOwner(ctx, tx, markers)
	require.ErrorIs(t, err, roles.ErrConflict)
}

// verifiedDay58 同一份证件归属在不同时刻的核对结果。
type verifiedDay58 struct {
	hours    int   // 相对当地生效日零点的小时数
	retained bool  // 是否仍有有效归属
	err      error // 还没生效时拒绝
}

// TestPER58OpeningVerifiedLocalDay 证件归属只记日期，要按原账套当地的日期核对，当天零点到早上八点也算已生效。
func TestPER58OpeningVerifiedLocalDay(t *testing.T) {
	ctx, db := data60(t)
	root, _ := seedOpeningIdentity60(t, ctx, db)
	tx, err := db.Tx(ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	book := tx.HcmBook.Create().SetTenantID(1).SetCode("day58").SetName("合成账套").SetTimeZone("Asia/Shanghai").SaveX(ctx)
	tx.HcmPerIdentifier.Create().SetTenantID(1).SetOriginBookID(book.ID).SetRevisionID(root.RevisionID).SetPersonID(root.ID).
		SetKind("VERIFIED").SetNamespace("CN_ID").SetSourceKey("verify").SetValueKey("CN_ID-marker").
		SetValidFrom(start).SetValidUntil(start.AddDate(0, 0, 1)).SetProofRef("核准凭据").ExecX(ctx)
	// 当地零点时 UTC 仍是前一天，失效日当天不再算有效。
	for _, step := range []verifiedDay58{{-1, false, roles.ErrConflict}, {0, true, nil}, {7, true, nil}, {8, true, nil}, {24, false, nil}} {
		q := data.OpeningFactQuery{Tenant: 1, Person: root.ID, At: start.Add(time.Duration(step.hours-8) * time.Hour)}
		retained, err := q.OpeningVerified(ctx, tx, map[string]string{"CN_ID-marker": "CN_ID"})
		require.ErrorIs(t, err, step.err, step.hours)
		require.Equal(t, step.retained, retained, step.hours)
	}
}
