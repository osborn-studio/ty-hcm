// 同版核验、本人提交和 HR 接手必须在当前原单上串行。
package localdb

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// review 针对当前经办和填写代准备的合成核查命令。
func (f entryGuard) review() data.EntryReviewCommand {
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	return data.EntryReviewCommand{Tenant: d.TenantID, Book: d.BookID, Member: d.OwnerMember, Binding: d.OwnerBindingID, OwnerEpoch: d.OwnerEpoch,
		Target: data.FormTarget{Case: d.CaseID, Revision: d.RevisionID, Version: d.Version, Epoch: d.FillEpoch}, Digest: d.BasisDigest,
		Actor: "operator", At: f.draft.Registration.At, Command: f.command("review", "operator"), Permitted: f.draft.Writable, Action: "CHECK"}
}

// TestPER0036GuardedSwitch 两人分别持本人和经办权限，同时提交与切换代录只能成功一笔。
func TestPER0036GuardedSwitch(t *testing.T) {
	f := issuedGuard(t)
	w := f.activeForm(t)
	hr := f.review()
	hr.Action, hr.Reason = "TO_PROXY", f.db.Client.HcmPerSecret.Create().SetTenantID(hr.Tenant).SetCaseID(hr.Target.Case).SetCommandID(hr.Command).
		SetItem("reason").SetUID(rand.Text()).SetCipher([]byte(rand.Text())).SetKeyVersion(1).SetDigest(hr.Digest).SaveX(f.ctx).ID
	submit := func(tx *ent.Tx) error { return data.SaveEntryForm(f.ctx, tx, w) }
	proxy := func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, hr) }
	require.ErrorIs(t, f.race(t, submit, proxy), roles.ErrConflict)
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	// 只提升一个代次，不能出现同时代录又已经提交的状态。
	require.Equal(t, w.Target.Epoch+1, d.FillEpoch)
	require.Equal(t, w.Target.Version+1, d.Version)
	require.True(t, d.Stage == "VERIFY" && d.FillMode == "SELF" || d.Stage == "FILL" && d.FillMode == "PROXY")
	verifyEntryGuard(t, f.db)
}

// TestPER0036GuardedReview 混入另一修订的原件核验依据应整批不写。
func TestPER0036GuardedReview(t *testing.T) {
	f := issuedGuard(t)
	w := f.activeForm(t)
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.SaveEntryForm(f.ctx, tx, w) }))
	q := f.review()
	k := data.ReviewClaim{Member: q.Member, Binding: q.Binding, Actor: q.Actor}
	proof := f.proof(q.Target.Revision, k)
	other := f.proof(f.revision(t, "other", "entry"), k)
	q.Items = []data.EntryItemDecision{{Key: "phone", Generation: 1, Proof: proof, Pass: true}, {Key: "identity.photo", Generation: 1, Proof: other, Pass: true}}
	// 不应有一项抢先落库。
	apply := func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, q) }
	require.ErrorIs(t, f.write(apply), roles.ErrConflict)
	require.Zero(t, f.db.Client.HcmPerReview.Query().CountX(f.ctx))
	q.Items[1].Proof = f.proof(q.Target.Revision, k)
	require.NoError(t, f.write(apply))
	require.Equal(t, 2, f.db.Client.HcmPerReview.Query().CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}
