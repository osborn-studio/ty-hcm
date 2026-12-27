// 居民身份证尾位大小写只影响录入形式，不改变身份，其他证件按各自类型处理。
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

const sampleID28 = "99000120000229018X"

// TestPER0026Uppercase 资料申请以小写录入，采用后按大写查重仍应唯一命中。
func TestPER0026Uppercase(t *testing.T) {
	f := newCorrection26(t, "ID")
	in := service.Correction{Field: "ID", Kind: "CN_ID", Value: strings.ToLower(sampleID28), Reason: "合成核证"}
	_, err := f.save26(in)
	require.NoError(t, err)
	f.install26(t)
	in.Value = sampleID28
	f.match26(t, in)
}

// TestPER0028CaseMarker 设置既有已核历史小写标记，含本人填写在内的两种录入必须都能检出。
func TestPER0028CaseMarker(t *testing.T) {
	for _, number := range []string{sampleID28, strings.ToLower(sampleID28)} {
		t.Run(number[17:], func(t *testing.T) {
			f := issuedGuard(t)
			m := f.materials25(t)
			values := map[string]string{"name": "新姓名", "identity.kind": "CN_ID", "identity.number": number}
			require.NoError(t, f.write(func(tx *ent.Tx) error { return m.Save(f.ctx, tx, values) }))
			p := f.person(f.revision(t, "other", "entry"))
			// 存量小写标记不依赖原文，清除后也要能匹配。
			marker, err := m.Store.Keys.DocumentMarker("CN_ID", []byte(strings.ToLower(sampleID28)))
			require.NoError(t, err)
			f.db.Client.HcmPerIdentifier.Create().SetTenantID(p.TenantID).SetPersonID(p.ID).SetOriginBookID(p.OriginBookID).
				SetRevisionID(p.RevisionID).SetKind("VERIFIED").SetNamespace("CN_ID").SetValueKey(marker).SetSourceKey("verified-old").
				SetProofRef("confirmed").SetValidFrom(f.draft.Registration.At).ExecX(f.ctx)
			f.matchLetter28(t, m, p.ID)
		})
	}
}

// matchLetter28 同一原单的密封引用、匹配标记和候选均来自真实仓储。
func (f entryGuard) matchLetter28(t *testing.T, m data.EntryMaterials, id int64) {
	t.Helper()
	marker, err := m.Store.Keys.DocumentMarker("CN_ID", []byte(sampleID28))
	require.NoError(t, err)
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		d := tx.HcmPerDocket.Query().OnlyX(f.ctx)
		q, err := m.Store.EntryCandidate(f.ctx, tx, d)
		require.NoError(t, err)
		require.Equal(t, marker, q.Marker)
		// 未按原单姓名命中时，仍须按原证件标记查到旧档。
		hits, err := data.LockCandidates(f.ctx, tx, q)
		require.NoError(t, err)
		require.Len(t, hits, 1)
		require.Equal(t, id, hits[0].Root)
		require.True(t, hits[0].Strong)
		return f.takeoverLetter28(tx, m.Store, d, hits[0])
	}))
}

// TestPER0026PreviousLetter 更正提交和实际采用均识别历史小写标记，护照不适用身份证规则。
func TestPER0026PreviousLetter(t *testing.T) {
	f := newCorrection26(t, "ID")
	in := service.Correction{Field: "ID", Kind: "CN_ID", Value: sampleID28, Reason: "合成持证人核实"}
	_, err := f.save26(in)
	require.NoError(t, err)
	check := func(tx *ent.Tx) error { return f.a.RequireDocumentOwner(f.ctx, tx) }
	require.NoError(t, f.write(check))
	// 申请后迁入一份已核实历史证件，只有小写标记。
	p := f.db.Client.HcmPerPerson.Create().SetTenantID(f.a.Tenant).SetOriginBookID(f.m.Use.Book).SetRevisionID(f.revision(t, "company", "identity")).
		SetPersonKey("another").SetPersonNo("another").SetDisplayName("合成他人").SetProofRef("checked").SetState("ACTIVE").SaveX(f.ctx)
	in.Value = strings.ToLower(sampleID28)
	f.verifiedOwner26(t, p, in)
	require.ErrorIs(t, f.write(check), roles.ErrConflict)
	f.m.Use.Command = f.command("again", "operator")
	_, err = f.save26(in)
	require.ErrorIs(t, err, roles.ErrConflict)
	in.Kind = "PASSPORT"
	_, err = f.save26(in)
	require.NoError(t, err)
}

// takeoverLetter28 交接重建与原件查重必须对旧标记得出相同的候选和强匹配结论。
func (f entryGuard) takeoverLetter28(tx *ent.Tx, store data.SecretRepo, d *ent.HcmPerDocket, hit perstore.Candidate) error {
	p, err := tx.HcmPerPerson.Get(f.ctx, hit.ID)
	if err != nil {
		return err
	}
	op := perstore.Takeover{Docket: d, At: f.draft.Registration.At, Names: []*ent.HcmPerReview{{CandidateID: &p.ID}}}
	op.Next.PersonKey, op.Next.BindingID = "other", d.OwnerBindingID+1
	op.Parties.Handlers = []string{"operator"}
	if err = store.TakeoverNameSet(f.ctx, tx, &op, []*ent.HcmPerPerson{p}); err != nil {
		return err
	}
	// 整组使用真实候选全集，下一经办与代次仅用于签署接手快照。
	want := perstore.CandidateSet{Tenant: d.TenantID, Book: d.BookID, Revision: d.RevisionID, Epoch: d.MatchEpoch + 1, Binding: op.Next.BindingID,
		Basis: d.BasisDigest, Subject: d.SubjectKey, Handlers: []string{"operator", "other"}, Rows: []perstore.Candidate{hit}}
	if want.Digest() != op.NameDigest {
		return roles.ErrConflict
	}
	return nil
}
