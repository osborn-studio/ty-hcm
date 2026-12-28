// 重复开户归回原账号必须实际能接续此前的填写稿。
package localdb

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
)

// TestPER0023OwnedForm 从直接稿发单，核准原账号后要能够进入填写、保存，旧稿版本失效。
func TestPER0023OwnedForm(t *testing.T) {
	f := guardedEntry(t)
	f.draft.Writable = append(f.draft.Writable, "registration")
	_, err := f.issue()
	require.NoError(t, err)
	op, k := f.transferOwner(t)
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	require.NoError(t, f.write(func(tx *ent.Tx) error { return op.Transfer(f.ctx, tx, d.RevisionID, k) }))
	a := f.db.Client.HcmPerEntryAccess.Query().Order(ent.Desc("id")).FirstX(f.ctx)
	s := identity.EntryScope{Tenant: f.hr.TenantID, Book: d.BookID, Case: d.CaseID, User: uint32(a.UserID), Member: uint32(a.MemberID), Access: a.ID, Version: a.Version, Epoch: a.Epoch, Binding: *a.BindingID}
	// 从受限入口重读实际写权和办理代，不接受只有账号关联成功。
	var form data.EntryForm
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		form, err = data.LoadEntryForm(f.ctx, tx, s, op.At)
		return err
	}))
	require.True(t, form.Writable)
	require.Equal(t, d.FillEpoch+1, form.Target.Epoch)
	require.Equal(t, k.Original.Subject, *f.db.Client.HcmRevision.GetX(f.ctx, d.RevisionID).SubjectKey)
	f.writeOwner23(t, s, form.Target)
}

// writeOwner23 已有在职工作时只改本单可填的资料，不改原在职资料。
func (f entryGuard) writeOwner23(t *testing.T, s identity.EntryScope, k data.FormTarget) {
	t.Helper()
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	require.Equal(t, "other", d.SubjectKey)
	require.Equal(t, k.Version, d.Version)
	w := data.SelfWrite{Target: k, Session: s, At: f.draft.Registration.At, Digest: d.BasisDigest}
	a := f.actor()
	a.UserID, a.MembershipID, a.Epoch = s.User, s.Member, s.Epoch
	m := data.EntryMaterials{Store: f.store25(t, a), Command: f.command("entry-material", "other"), Write: w}
	// 只写允许单独变更的本单登记附项，第二次按同版本写必须失败。
	run := func(tx *ent.Tx) error {
		return m.Save(f.ctx, tx, map[string]string{"registration": "合成登记附项"})
	}
	// 人员键不是命令身份，须从已接回的本人入口还原账号、成员、绑定和代次。
	err := f.write(run)
	require.Error(t, err)
	require.ErrorIs(t, err, roles.ErrForbidden)
	m.Command = f.selfMaterialCommand25("entry-material", w)
	require.NoError(t, f.write(run))
	require.Error(t, f.write(run))
}

// TestPER0023OwnedStages 重新归属后待补交仍由原账号填写，代录仍由当前经办办理。
func TestPER0023OwnedStages(t *testing.T) {
	for _, mode := range []string{"SELF", "PROXY"} {
		t.Run(mode, func(t *testing.T) {
			f := issuedGuard(t)
			if mode == "PROXY" {
				store := f.store25(t, f.actor())
				q := f.review()
				q.Action, q.Reason = "TO_PROXY", f.seal25(t, store, q, "REASON")
				require.NoError(t, f.write(func(tx *ent.Tx) error { return data.RecordEntryReview(f.ctx, tx, q) }))
			} else {
				f.db.Client.HcmPerDocket.Update().SetStage("SUPPLEMENT").AddVersion(1).ExecX(f.ctx)
			}
			// 核实前的稿件版本失效，旧账号的会话不得继续写。
			f.verifyOwnedStage23(t, mode)
		})
	}
}

// verifyOwnedStage23 交回账号不能改办理步骤、提交方式或旧操作人的回避历史。
func (f entryGuard) verifyOwnedStage23(t *testing.T, mode string) {
	t.Helper()
	op, k := f.transferOwner(t)
	c := f.db.Client
	old := c.HcmPerDocket.Query().OnlyX(f.ctx)
	require.NoError(t, f.write(func(tx *ent.Tx) error { return op.Transfer(f.ctx, tx, old.RevisionID, k) }))
	row := c.HcmPerDocket.GetX(f.ctx, old.ID)
	require.Equal(t, k.Original.Subject, row.SubjectKey)
	require.Equal(t, old.FillMode, row.FillMode)
	require.Equal(t, old.Stage, row.Stage)
	require.Equal(t, old.FillEpoch+1, row.FillEpoch)
	// 代录人使用绑定，本人使用登记号和已核定账号。
	if mode == "SELF" {
		require.NotEqual(t, *old.WriterRef, *row.WriterRef)
	} else {
		require.Equal(t, *old.WriterRef, *row.WriterRef)
	}
	live := c.HcmPerExclusion.Query().Where(hcmperexclusion.ClosedAtIsNil()).OnlyX(f.ctx)
	require.Equal(t, row.SubjectKey, live.SubjectKey)
	require.Equal(t, row.RevisionID, live.RevisionID)
	verifyEntryGuard(t, f.db)
}
