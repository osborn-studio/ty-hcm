// 本人归属更正必须先锁当前经办、误开账号和核准原账号，再看真实工作和入口。
package localdb

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// transferOwner 准备原账号的真实工作，不允许从请求接受在职标志。
func (f entryGuard) transferOwner(t *testing.T) (data.EntryOperator, data.EntryTransfer) {
	t.Helper()
	c, ctx := f.db.Client, f.ctx
	r := c.HcmPerEntryAccess.Query().OnlyX(ctx)
	reg := c.HcmPerRegistration.GetX(ctx, r.RegistrationID)
	member, binding := f.checker()
	user := c.HcmPersonBinding.GetX(ctx, binding)
	a := f.draft.Registration
	a.Subject, a.Case, a.Command, a.Login, a.Name = "other", r.CaseID, f.command("recheck", "operator"), "", ""
	a.Owner = &data.EntryOwner{User: uint32(user.UserID), Member: uint32(member), Binding: binding, Epoch: 1}
	// 在核准原账号下建立多家公司工作，验证移交后仍保留其正常权限。
	owner := c.HcmPerPerson.Create().SetTenantID(r.TenantID).SetOriginBookID(r.BookID).SetRevisionID(f.revision(t, "company", "entry")).
		SetPersonKey(a.Subject).SetPersonNo("other").SetDisplayName("合成人员").SetProofRef("confirmed").SetState("ACTIVE").SaveX(ctx)
	f.works(t, owner)
	prev := data.EntryExpiry{Tenant: a.Tenant, User: uint32(r.UserID), Epoch: r.Epoch, Access: r.ID, Version: r.Version, Command: a.Command, At: a.At}
	actor := f.actor()
	actor.Epoch = 1
	op := data.EntryOperator{Actor: actor, Binding: f.draft.Binding, Person: "operator", At: a.At}
	return op, data.EntryTransfer{Original: a, Previous: prev, RegistrationVersion: reg.Version, PreviousSubject: reg.SubjectKey}
}

// TestPER0023OwnershipLock 在职标记由锁内两公司工作决定，旧会话不能操作。
func TestPER0023OwnershipLock(t *testing.T) {
	f := issuedGuard(t)
	op, k := f.transferOwner(t)
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	run := func(tx *ent.Tx) error { return op.Transfer(f.ctx, tx, d.RevisionID, k) }
	op.Actor.Epoch++
	require.ErrorIs(t, f.write(run), roles.ErrForbidden)
	op.Actor.Epoch--
	require.NoError(t, f.write(run))
	access := f.db.Client.HcmPerEntryAccess.Query().Order(ent.Desc("id")).FirstX(f.ctx)
	require.False(t, access.Dedicated)
	require.Equal(t, int64(k.Original.Owner.User), access.UserID)
	require.Equal(t, int64(1), access.Epoch)
	verifyEntryGuard(t, f.db)
}

// TestPER0024CancelLock 正确原单才能登记取消回查，已过成员截止的原经办不得继续。
func TestPER0024CancelLock(t *testing.T) {
	f := issuedGuard(t)
	c, ctx := f.db.Client, f.ctx
	r := c.HcmPerEntryAccess.Query().OnlyX(ctx)
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	k := data.EntryExpiry{Tenant: f.hr.TenantID, User: uint32(r.UserID), Epoch: r.Epoch, Access: r.ID, Version: r.Version,
		Command: f.command("cancel", "operator"), At: f.draft.Registration.At.Add(time.Hour)}
	a := f.actor()
	a.Epoch = 1
	op := data.EntryOperator{Actor: a, Binding: d.OwnerBindingID, Person: "operator", At: k.At}
	// 在办理时刻结束成员资格，验证原单和入口均未被取消。
	c.Membership.UpdateOneID(a.MembershipID).SetEndAt(k.At).ExecX(ctx)
	run := func(tx *ent.Tx) error { return op.Cancel(ctx, tx, d.RevisionID, k) }
	require.ErrorIs(t, f.write(run), roles.ErrForbidden)
	require.Equal(t, "PENDING", c.HcmPerEntryAccess.GetX(ctx, r.ID).State)
	c.Membership.UpdateOneID(a.MembershipID).ClearEndAt().ExecX(ctx)
	require.NoError(t, f.write(run))
	require.Equal(t, "CANCELLED", c.HcmPerEntryAccess.GetX(ctx, r.ID).State)
	verifyEntryGuard(t, f.db)
}
