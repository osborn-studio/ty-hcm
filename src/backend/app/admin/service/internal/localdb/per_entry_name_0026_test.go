// 姓名候选应跟随已核准的人员现值，不能提前使用待批或退回资料。
package localdb

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/service"
	"strings"
	"testing"
)

// TestPER0026AdoptedName 姓名采用前后都从企业真实查重入口读取，证件故意不命中。
func TestPER0026AdoptedName(t *testing.T) {
	f := newCorrection26(t, "NAME")
	old := f.db.Client.HcmPerPerson.GetX(f.ctx, f.a.Person)
	in := service.Correction{Field: "NAME", Value: "合成新姓名", Reason: "合成改名核查"}
	_, err := f.save26(in)
	require.NoError(t, err)
	marker := strings.Repeat("f", 64)
	require.Empty(t, f.candidates26(t, in.Value, marker))
	require.Len(t, f.candidates26(t, old.DisplayName, marker), 1)
	// 只有采用命令可以同步人员姓名和查重所依赖的版本。
	f.a.Keys = f.m.Store.Keys
	f.install26(t)
	hits := f.candidates26(t, in.Value, marker)
	require.Len(t, hits, 1)
	require.False(t, hits[0].Strong)
	require.Equal(t, old.ID, hits[0].ID)
	require.Equal(t, old.Version+1, hits[0].Version)
	require.Empty(t, f.candidates26(t, old.DisplayName, marker))
	verifyEntryGuard(t, f.db)
}

// candidates26 未直接按人员号过滤，须由姓名或核准证件检出原档。
func (f correction26) candidates26(t *testing.T, name, marker string) []perstore.Candidate {
	t.Helper()
	var hits []perstore.Candidate
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		hits, err = data.LockCandidates(f.ctx, tx, data.CandidateQuery{Tenant: f.a.Tenant, Name: name, Document: "PASSPORT", Marker: marker})
		return err
	}))
	return hits
}

// TestPER0028ChangedName 正式改名使在办组的候选发生变化，核验必须整组失效。
func TestPER0028ChangedName(t *testing.T) {
	f := issuedGuard(t)
	q, _ := f.nameReview(t)
	c := f.nameCorrection26(t, q.Command.Check.Candidate)
	_, err := c.save26(service.Correction{Field: "NAME", Value: "合成另一姓名", Reason: "合成改名"})
	require.NoError(t, err)
	check := func(tx *ent.Tx) error { return q.InvalidateChanged(f.ctx, tx) }
	require.ErrorIs(t, f.write(check), roles.ErrConflict)
	// 变更前没有失效依据，正式采用后原核查和待办同时失效。
	c.install26(t)
	require.NoError(t, f.write(check))
	require.Equal(t, "INVALID", f.db.Client.HcmPerReview.GetX(f.ctx, q.Command.Review).State)
	require.NotNil(t, f.db.Client.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool).ClosedAt)
	require.Equal(t, q.Command.Set.Epoch+1, f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx).MatchEpoch)
}

// nameCorrection26 以在办同名核查中的原候选建立更正，不另外捏造生效人员。
func (f entryGuard) nameCorrection26(t *testing.T, id int64) correction26 {
	t.Helper()
	rev := f.revision(t, "company", "identity")
	p := f.db.Client.HcmPerPerson.GetX(f.ctx, id)
	s := f.store25(t, f.actor())
	a := data.ProfileAdoption{Tenant: p.TenantID, Person: id, Field: "NAME", Command: f.command("profile", "operator"), At: f.draft.Registration.At, Keys: s.Keys, Revision: &rev}
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		a.Uses, err = data.LockProfileWorks(f.ctx, tx, data.ProfileWorkQuery{Tenant: p.TenantID, Person: id, At: a.At})
		return err
	}))
	u := data.SecretUse{Tenant: p.TenantID, Person: id, Command: a.Command, Book: a.Uses[0].Book, Company: a.Uses[0].Company, Subject: p.PersonKey, Scope: "profile/change"}
	return correction26{entryGuard: f, m: service.ProfileMaterials{Store: s, Use: u}, a: a}
}
