// 无照片旧档按已核名册、标记和工号经历逐人核证，事实不足时不得放行。
package localdb

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0028NoPhotoProof 旧档缺件事实齐全才能核证，缺标记或经历只留待补证。
func TestPER0028NoPhotoProof(t *testing.T) {
	f := issuedGuard(t)
	rev := f.revision(t, "archive", "entry")
	p := f.person(rev)
	// 把夹具原单作为候选旧档的办成记录，未收照片仍保留已核名册。
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		if err := tx.HcmPerIdentifier.Create().SetTenantID(p.TenantID).SetOriginBookID(p.OriginBookID).SetRevisionID(rev).
			SetPersonID(p.ID).SetKind("VERIFIED").SetNamespace("CN_ID").SetSourceKey("verify").SetValueKey(strings.Repeat("c", 64)).
			SetProofRef("checked").SetValidFrom(time.Now().AddDate(-1, 0, 0)).Exec(f.ctx); err != nil {
			return err
		}
		return tx.HcmPerDocket.Update().SetPersonID(p.ID).SetStage("APPLIED").SetSubjectKey(p.PersonKey).Exec(f.ctx)
	}))
	set := perstore.CandidateSet{Tenant: p.TenantID, Book: p.OriginBookID, Rows: []perstore.Candidate{{ID: p.ID, Root: p.ID, Photo: "NEVER"}}}
	var proof data.NamePhotoProof
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		proof, err = data.NamePhotoProofFor(f.ctx, tx, set, p.ID)
		return err
	}))
	require.False(t, proof.Available)
	require.True(t, proof.MissingProof)
	require.True(t, proof.Marker)
	require.True(t, proof.Register)
	require.True(t, proof.History)
	// 缺少已核标记和工号经历的旧档只能待补证，不能按缺件规则判同人或异人。
	rev2 := f.revision(t, "archive2", "entry")
	p2 := f.db.Client.HcmPerPerson.Create().SetTenantID(p.TenantID).SetOriginBookID(p.OriginBookID).SetRevisionID(rev2).
		SetPersonKey("archive-two").SetPersonNo("archive-two").SetDisplayName(p.DisplayName).SetProofRef("checked").SetState("ACTIVE").SaveX(f.ctx)
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		return tx.HcmPerDocket.Update().SetPersonID(p2.ID).SetSubjectKey("archive-two").Exec(f.ctx)
	}))
	missingSet := perstore.CandidateSet{Tenant: p2.TenantID, Book: p2.OriginBookID, Rows: []perstore.Candidate{{ID: p2.ID, Root: p2.ID, Photo: "NEVER"}}}
	var missing data.NamePhotoProof
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		missing, err = data.NamePhotoProofFor(f.ctx, tx, missingSet, p2.ID)
		return err
	}))
	require.True(t, missing.MissingProof)
	require.False(t, missing.Marker)
	require.False(t, missing.History)
}
