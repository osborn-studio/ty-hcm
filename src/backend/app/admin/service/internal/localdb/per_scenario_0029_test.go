// P71、P115 合并后的两个已核历史号码都须定位同一保留档案，查重不能恢复照片或旧密文。
package localdb

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"testing"
)

// TestPER0029MergedNumbers 使用已生效清单和两份独立核验来源，按标记查找不依赖姓名或原图。
func TestPER0029MergedNumbers(t *testing.T) {
	f := guardedEntry(t)
	q := f.splitDraft29(t)
	s := f.store25(t, q.Operator.Actor)
	c, ctx := f.db.Client, f.ctx
	amount := c.HcmPerSecret.Query().CountX(ctx)
	assets := c.HcmPerAsset.Query().CountX(ctx)
	root, old := q.Check.From, q.Check.To
	// 既有标识保留自己最早的档案号，不能覆盖为统一的新号码。
	first := f.historical29(t, s, root, "SYNTHETIC29-A")
	second := f.historical29(t, s, old, "SYNTHETIC29-B")
	require.NotEqual(t, first.Marker, second.Marker)
	f.singleRoot29(t, first, root.ID, root)
	f.singleRoot29(t, second, old.ID, root)
	require.Equal(t, amount, c.HcmPerSecret.Query().CountX(ctx))
	require.Equal(t, assets, c.HcmPerAsset.Query().CountX(ctx))
	verifyEntryGuard(t, f.db)
}

// historical29 与登记使用相同的 0019 标记，不写证件原文或临时照片。
func (f entryGuard) historical29(t *testing.T, s data.SecretRepo, v directory.ResolutionFile, number string) data.CandidateQuery {
	t.Helper()
	raw := []byte(number)
	defer clear(raw)
	marker, err := s.Keys.DocumentMarker("CN_ID", raw)
	require.NoError(t, err)
	ctx, c := f.ctx, f.db.Client
	p := c.HcmPerPerson.GetX(ctx, v.ID)
	c.HcmPerIdentifier.Create().SetTenantID(p.TenantID).SetOriginBookID(p.OriginBookID).SetRevisionID(p.RevisionID).
		SetPersonID(p.ID).SetKind("VERIFIED").SetNamespace("CN_ID").SetValueKey(marker).SetSourceKey(v.Key).
		SetProofRef("verified").SetValidFrom(f.draft.Registration.At).ExecX(ctx)
	return data.CandidateQuery{Tenant: p.TenantID, Document: "CN_ID", Marker: marker, Name: "不匹配的合成姓名"}
}

// singleRoot29 原号、归属根和持有人逐一查证。变更证件种类不会误认同号。
func (f entryGuard) singleRoot29(t *testing.T, q data.CandidateQuery, id int64, root directory.ResolutionFile) {
	t.Helper()
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		rows, err := data.LockCandidates(f.ctx, tx, q)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.True(t, rows[0].Strong)
		require.Equal(t, id, rows[0].ID)
		require.Equal(t, root.ID, rows[0].Root)
		require.Equal(t, root.Key, rows[0].Owner)
		// 相同标记不能借用另一个证件种类的归属。
		q.Document = "PASSPORT"
		wrong, err := data.LockCandidates(f.ctx, tx, q)
		require.Empty(t, wrong)
		return err
	}))
}
