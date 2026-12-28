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
	f.archiveProof28(t, rev, p)
	set := archiveSet28(p)
	before := f.namePhotoProof28(t, set, p.ID)
	require.True(t, before.Marker)
	require.False(t, before.History)
	for _, u := range f.works(t, p) {
		set.Set.Rows[0].Works = append(set.Set.Rows[0].Works, u.Work)
	}
	proof := f.namePhotoProof28(t, set, p.ID)
	require.False(t, proof.Available)
	require.True(t, proof.MissingProof && proof.Marker && proof.Register && proof.History)
	f.checkMissingName28(t, p)
}

// checkMissingName28 缺少已核标记和工号经历的旧档只能待补证。
func (f entryGuard) checkMissingName28(t *testing.T, p *ent.HcmPerPerson) {
	rev2 := f.revision(t, "archive2", "entry")
	p2 := f.db.Client.HcmPerPerson.Create().SetTenantID(p.TenantID).SetOriginBookID(p.OriginBookID).SetRevisionID(rev2).
		SetPersonKey("archive-two").SetPersonNo("archive-two").SetDisplayName(p.DisplayName).SetProofRef("checked").SetState("ACTIVE").SaveX(f.ctx)
	// 新候选只有已核名册，没有标记和经历。
	f.switchArchiveDocket(t, p2)
	missingSet := archiveSet28(p2)
	missing := f.namePhotoProof28(t, missingSet, p2.ID)
	require.True(t, missing.MissingProof)
	require.False(t, missing.Marker || missing.History)
}

// archiveProof28 为旧档写已核标记并把夹具原单登记为已办成。
func (f entryGuard) archiveProof28(t *testing.T, rev int64, p *ent.HcmPerPerson) {
	t.Helper()
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		if err := tx.HcmPerIdentifier.Create().SetTenantID(p.TenantID).SetOriginBookID(p.OriginBookID).SetRevisionID(rev).
			SetPersonID(p.ID).SetKind("VERIFIED").SetNamespace("CN_ID").SetSourceKey("verify").SetValueKey(strings.Repeat("c", 64)).
			SetProofRef("checked").SetValidFrom(time.Now().AddDate(-1, 0, 0)).Exec(f.ctx); err != nil {
			return err
		}
		return tx.HcmPerDocket.Update().SetPersonID(p.ID).SetStage("APPLIED").SetSubjectKey(p.PersonKey).Exec(f.ctx)
	}))
}

// switchArchiveDocket 将旧档原单指向新的候选并保留未收照片状态。
func (f entryGuard) switchArchiveDocket(t *testing.T, p *ent.HcmPerPerson) {
	t.Helper()
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		return tx.HcmPerDocket.Update().SetPersonID(p.ID).SetSubjectKey("archive-two").Exec(f.ctx)
	}))
}

// namePhotoProof28 以当前事务读取候选无照片依据。
func (f entryGuard) namePhotoProof28(t *testing.T, set data.NamePhotoGroup, candidate int64) data.NamePhotoProof {
	t.Helper()
	var proof data.NamePhotoProof
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		set.At = time.Now()
		proof, err = data.NamePhotoProofFor(f.ctx, tx, set, candidate)
		return err
	}))
	return proof
}

// archiveSet28 两方号码来源独立，旧档号码从事务内已核标识加载。
func archiveSet28(p *ent.HcmPerPerson) data.NamePhotoGroup {
	row := perstore.Candidate{ID: p.ID, Root: p.ID, Version: p.Version, RootVersion: p.Version, Person: p.PersonKey, Owner: p.PersonKey, Photo: "NEVER"}
	return data.NamePhotoGroup{Set: perstore.CandidateSet{Tenant: p.TenantID, Book: p.OriginBookID, Rows: []perstore.Candidate{row}},
		Query: data.CandidateQuery{Tenant: p.TenantID, Document: "CN_ID", Marker: strings.Repeat("b", 64)}}
}
