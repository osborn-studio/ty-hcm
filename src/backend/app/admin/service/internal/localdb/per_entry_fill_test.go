// 入职激活后的本人填报直接走真实入口、原修订和证据表。
package localdb

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// activeForm 用真实激活升代后的入口承接本人填报。
func (f *entryGuard) activeForm(t *testing.T) data.SelfWrite {
	t.Helper()
	use := f.ticket(t)
	use.Verified.Command = f.command("consume", f.draft.Registration.Subject)
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.ConsumeActivation(f.ctx, tx, use) }))
	a := f.db.Client.HcmPerEntryAccess.Query().Order(ent.Desc("id")).FirstX(f.ctx)
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	// 校验会话对象来自当前账号和本单，身份票据由 0024 另验。
	s := identity.EntryScope{Tenant: f.hr.TenantID, Book: d.BookID, Case: d.CaseID, User: uint32(a.UserID), Member: uint32(a.MemberID),
		Access: a.ID, Version: a.Version, Epoch: a.Epoch, Binding: *a.BindingID}
	// 本人提交必须随本次声明传入同企业材料仓储和命令。
	actor := roles.Actor{TenantID: s.Tenant, UserID: s.User, MembershipID: s.Member, BookID: s.Book, Epoch: 1}
	return data.SelfWrite{Session: s, Store: f.store25(t, actor), Command: f.command("entry-submit", use.Verified.Subject), Target: data.FormTarget{Case: d.CaseID, Revision: d.RevisionID, Version: d.Version, Epoch: d.FillEpoch}, At: use.Verified.At,
		Digest: d.BasisDigest, Submit: true, Truth: f.proof(d.RevisionID, data.ReviewClaim{Member: a.MemberID, Binding: s.Binding, Actor: use.Verified.Subject})}
}

// TestPER0035GuardedTruth 只允许本单本人提交，不能使用经办人的真实性勾选。
func TestPER0035GuardedTruth(t *testing.T) {
	f := issuedGuard(t)
	w := f.activeForm(t)
	a := w.Session
	bad := w
	bad.Truth = f.proof(w.Target.Revision, data.ReviewClaim{Member: int64(f.hr.MembershipID), Binding: f.draft.Binding, Actor: "operator"})
	require.ErrorIs(t, f.write(func(tx *ent.Tx) error { return data.SaveEntryForm(f.ctx, tx, bad) }), roles.ErrConflict)
	// 真本人在另一修订留的证据也不能用于本单。
	bad.Truth = f.proof(f.revision(t, "other", "entry"), data.ReviewClaim{Member: int64(a.Member), Binding: a.Binding, Actor: "registration"})
	require.ErrorIs(t, f.write(func(tx *ent.Tx) error { return data.SaveEntryForm(f.ctx, tx, bad) }), roles.ErrConflict)
	require.NoError(t, f.write(func(tx *ent.Tx) error { return data.SaveEntryForm(f.ctx, tx, w) }))
	require.Equal(t, "VERIFY", f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx).Stage)
	verifyEntryGuard(t, f.db)
}
