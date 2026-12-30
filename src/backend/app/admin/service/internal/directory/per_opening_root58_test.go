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
