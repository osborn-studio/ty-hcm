// 原单与账号在同一笔登记事务归根，不给临时登记猜测人员。
package localdb

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperexclusion"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/service"
)

// issueLinked34 经同一密封流程建立核准安排，登记及账号只交给正式开户流程处理。
func (f entryGuard) issueLinked34(t *testing.T) int64 {
	t.Helper()
	a := &f.draft.Registration
	a.AfterVerified = data.AssociateEntry(a.Tenant)
	terms := service.IssuedTerms{}
	terms.Offer.Company, terms.Offer.Store, terms.Offer.Start, terms.Offer.Amount = a.Company, f.draft.Store, f.draft.Start, "10888.39"
	seal := terms.Seal(f.store25(t, f.actor()), f.draft)
	var id int64
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		id, err = data.IssueEntry(f.ctx, tx, f.draft, seal)
		return err
	}))
	return id
}

// TestPER0034AccountLink 正式办理稿的核准安排与原登记关联，不能等待建档时才绑定已知人员。
func TestPER0034AccountLink(t *testing.T) {
	f := guardedEntry(t)
	p := f.person(f.revision(t, "branch", "entry"))
	a := &f.draft.Registration
	a.Subject = p.PersonKey
	id := f.issueLinked34(t)
	d := f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx)
	require.Equal(t, id, d.CaseID)
	require.Equal(t, &p.ID, d.PersonID)
	require.Equal(t, p.PersonKey, d.SubjectKey)
	// 原命令重放不额外换版，不多开账号。
	replay := f.issueLinked34(t)
	require.Equal(t, id, replay)
	require.Equal(t, d.Version, f.db.Client.HcmPerDocket.GetX(f.ctx, d.ID).Version)
	require.Equal(t, 1, f.db.Client.HcmPerEntryAccess.Query().CountX(f.ctx))
}

// TestPER0034TransferLink 未定本人时原单留空，核实并归回原账号后同一原单、入口与在办记录均指向本人。
func TestPER0034TransferLink(t *testing.T) {
	prior := guardedEntry(t)
	// 原账号已有两份工作，另在未任职的新公司发单。
	f := prior
	f.draft.Registration.Company = "new-employer"
	f.issueLinked34(t)
	op, k := prior.transferOwner(t)
	db, ctx := f.db.Client, f.ctx
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	require.Nil(t, d.PersonID)
	k.Original.Company = d.CompanyKey
	k.Original.AfterVerified = data.AssociateEntry(k.Original.Tenant)
	require.NoError(t, f.write(func(tx *ent.Tx) error { return op.Transfer(ctx, tx, d.RevisionID, k) }))
	// 正式归属取自实际核验后的原档案，不能沿用误开的专号。
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	row := db.HcmPerDocket.GetX(ctx, d.ID)
	require.Equal(t, &p.ID, row.PersonID)
	require.Equal(t, p.PersonKey, row.SubjectKey)
	slot := db.HcmPerExclusion.Query().Where(hcmperexclusion.ClosedAtIsNil()).OnlyX(ctx)
	require.Equal(t, row.CaseID, slot.CaseID)
	require.Equal(t, p.PersonKey, slot.SubjectKey)
}

// TestPER0034TransferBusy 正式核实时发现同公司已经在职，原入口和登记完整回滚。
func TestPER0034TransferBusy(t *testing.T) {
	f := guardedEntry(t)
	f.issueLinked34(t)
	op, k := f.transferOwner(t)
	db, ctx := f.db.Client, f.ctx
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	k.Original.AfterVerified = data.AssociateEntry(k.Original.Tenant)
	err := f.write(func(tx *ent.Tx) error { return op.Transfer(ctx, tx, d.RevisionID, k) })
	require.ErrorIs(t, err, flow.ErrConflict)
	require.Nil(t, db.HcmPerDocket.GetX(ctx, d.ID).PersonID)
	require.Equal(t, d.Version, db.HcmPerDocket.GetX(ctx, d.ID).Version)
	require.Equal(t, "PENDING", db.HcmPerEntryAccess.Query().OnlyX(ctx).State)
	require.Equal(t, k.PreviousSubject, db.HcmPerRegistration.Query().OnlyX(ctx).SubjectKey)
}
