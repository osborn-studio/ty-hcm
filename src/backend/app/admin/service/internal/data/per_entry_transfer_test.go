// 误开的专用账号收回原入口，核准原账号后重新授权，不复制角色和密码。
package data

import (
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"testing"
)

// verifiedTransfer 由测试替身提供已复核归属的原账号与来源。
func verifiedTransfer(ctx context.Context, c *ent.Client, a Activation) EntryTransfer {
	old := c.HcmPerEntryAccess.Query().Where(hcmperentryaccess.StateNEQ("INVALID")).OnlyX(ctx)
	row := c.HcmPerRegistration.GetX(ctx, old.RegistrationID)
	in := EntryRegistration{AfterVerified: checkAssociation23, Tenant: a.Tenant, Book: old.BookID, Case: old.CaseID, Command: 21, Issuer: 2, Company: *row.CompanyKey, Key: row.RegKey,
		Subject: "confirmed-owner", VerifiedRef: "rechecked", BodyDigest: *row.BodyDigest, ScopeDigest: row.ScopeDigest, Login: "known-owner", At: a.At}
	// 当前修订与发单共用原单指针。
	rev := c.HcmRevision.Create().SetTenantID(row.TenantID).SetBookID(in.Book).SetCaseID(in.Case).SetRevisionNo(1).
		SetOwnerMemberID(int64(in.Issuer)).SetOwnerBindingID(7).SetSubjectKey(row.SubjectKey).SetFormKey("entry").SetFormVersion("1").
		SetPayload([]byte("{}")).SetApprovalState("DRAFT").SaveX(ctx)
	originalForm23(ctx, c, rev, old)
	knownOwner(ctx, c, &in)
	workingAlias23(ctx, c, in.Subject, "UTC")
	return EntryTransfer{Original: in, Previous: EntryExpiry{Tenant: a.Tenant, User: a.User, Access: old.ID, Version: old.Version,
		Epoch: old.Epoch, At: a.At, Command: in.Command}, RegistrationVersion: row.Version, PreviousSubject: row.SubjectKey}
}

// moveEntry 核实失败不得部分收权。
func moveEntry(ctx context.Context, c *ent.Client, in EntryTransfer) error {
	tx, err := c.Tx(ctx)
	if err != nil {
		return err
	}
	if err = TransferEntry(ctx, tx, in); err != nil {
		if rollback := tx.Rollback(); rollback != nil {
			return rollback
		}
		return err
	}
	return tx.Commit()
}

// TestPER0023Transfer 已领票的误开户先撤票，原账号只获得原单且在职不升代。
func TestPER0023Transfer(t *testing.T) {
	ctx, c, a := activationFixture(t)
	ticket := issueForEntry(t, ctx, c, a)
	in := verifiedTransfer(ctx, c, a)
	bad := in
	bad.RegistrationVersion++
	require.Error(t, moveEntry(ctx, c, bad))
	require.NotNil(t, c.UserCredential.Query().OnlyX(ctx).ActivateTokenHash)
	require.NoError(t, moveEntry(ctx, c, in))
	require.Nil(t, c.UserCredential.Query().OnlyX(ctx).ActivateTokenHash)
	a.Operator = a.User
	require.Error(t, consumeForEntry(ctx, c, a, ticket))
	assertTransferred(t, ctx, c, in)
}

// TestPER0023TransferActivated 对已激活专号收权并终止原绑定，不能误停其他活跃工作。
func TestPER0023TransferActivated(t *testing.T) {
	ctx, c, a := activationFixture(t)
	ticket := issueForEntry(t, ctx, c, a)
	a.Operator, a.Command = a.User, a.Command+1
	require.NoError(t, consumeForEntry(ctx, c, a, ticket))
	in := verifiedTransfer(ctx, c, a)
	work := workingAlias23(ctx, c, in.PreviousSubject, "Asia/Shanghai")
	require.Error(t, moveEntry(ctx, c, in))
	c.HcmPerEmployment.UpdateOne(work).SetValidUntil(work.ValidFrom.AddDate(0, 0, 1)).ExecX(ctx)
	require.NoError(t, moveEntry(ctx, c, in))
	require.NotNil(t, c.HcmPersonBinding.Query().Order(ent.Asc("id")).FirstX(ctx).EndedAt)
	assertTransferred(t, ctx, c, in)
}

// assertTransferred 原单唯一、旧版会话失效、核准账号保留原代次。
func assertTransferred(t *testing.T, ctx context.Context, c *ent.Client, in EntryTransfer) {
	active := c.HcmPerEntryAccess.Query().Where(hcmperentryaccess.StateNEQ("INVALID")).OnlyX(ctx)
	require.Equal(t, int64(in.Original.Owner.User), active.UserID)
	require.Equal(t, in.Original.Owner.Binding, *active.BindingID)
	require.Equal(t, in.Original.Case, active.CaseID)
	require.False(t, active.Dedicated)
	require.Equal(t, "DISABLED", string(*c.User.GetX(ctx, in.Previous.User).Status))
	require.Equal(t, in.Previous.Epoch+1, c.HcmAccountEpoch.GetX(ctx, int64(in.Previous.User)).Version)
	require.Equal(t, in.Original.Owner.Epoch, c.HcmAccountEpoch.GetX(ctx, active.UserID).Version)
	require.Equal(t, 1, c.HcmPerRegistration.Query().CountX(ctx))
	require.Error(t, moveEntry(ctx, c, in))
}

// TestPER0023VerifiedTransfer 归属复核用当前修订和新版本，关联失败不得收走原入口。
func TestPER0023VerifiedTransfer(t *testing.T) {
	ctx, c, a := activationFixture(t)
	in := verifiedTransfer(ctx, c, a)
	original := c.HcmRevision.Query().OnlyX(ctx)
	called := false
	in.Original.AfterVerified = func(ctx context.Context, tx *ent.Tx, v VerifiedEntry) error {
		row := tx.HcmPerRegistration.GetX(ctx, v.ID)
		require.Equal(t, "VERIFIED", row.State)
		require.Equal(t, in.Original.VerifiedRef, *row.VerifiedRef)
		require.Equal(t, in.RegistrationVersion+1, v.Version)
		require.Equal(t, original.ID, v.Revision)
		// 模拟关联中断，核对已升代的登记和旧账号能否一起回滚。
		called = true
		return context.Canceled
	}
	require.ErrorIs(t, moveEntry(ctx, c, in), context.Canceled)
	require.True(t, called)
	require.Equal(t, "PENDING", c.HcmPerEntryAccess.Query().OnlyX(ctx).State)
	require.Equal(t, in.RegistrationVersion, c.HcmPerRegistration.Query().OnlyX(ctx).Version)
}

// checkAssociation23 轻量夹具只核对本人已核、修订及登记版本，不写正式档案。
func checkAssociation23(ctx context.Context, tx *ent.Tx, v VerifiedEntry) error {
	r, err := tx.HcmPerRegistration.Get(ctx, v.ID)
	if err != nil {
		return err
	}
	if r.State != "VERIFIED" || r.Version != v.Version || v.Revision <= 0 {
		return errors.New("登记核实不符")
	}
	return nil
}

// originalForm23 原账号只能接回已发出的原单，补齐原稿的填写人和实际占用。
func originalForm23(ctx context.Context, c *ent.Client, rev *ent.HcmRevision, old *ent.HcmPerEntryAccess) {
	c.HcmPerDocket.Create().SetTenantID(rev.TenantID).SetBookID(rev.BookID).SetCaseID(rev.CaseID).SetRootCaseID(rev.CaseID).
		SetRevisionID(rev.ID).SetKind("ENTRY").SetSubjectKey(*rev.SubjectKey).SetCompanyKey("company").SetOrgID(2).
		SetOwnerMember(rev.OwnerMemberID).SetOwnerBindingID(rev.OwnerBindingID).SetStage("FILL").SetFillMode("SELF").SetFillEpoch(1).
		SetWriterRef(entryWriter(old)).SetAllowedFields([]byte("[]")).SetBasisDigest("verified").SetForm([]byte("{}")).ExecX(ctx)
	c.HcmPerExclusion.Create().SetTenantID(rev.TenantID).SetCaseID(rev.CaseID).SetRevisionID(rev.ID).
		SetSubjectKey(*rev.SubjectKey).SetCompanyKey("company").SetKind("ENTRY").SetSlotKey("old").ExecX(ctx)
}

// TestPER0023TransferStore 来源稿仍以核准门店定位，只有办理原单切换到确认的登记主体。
func TestPER0023TransferStore(t *testing.T) {
	ctx, c, a := activationFixture(t)
	in := verifiedTransfer(ctx, c, a)
	rev := c.HcmRevision.Query().OnlyX(ctx)
	c.HcmRevision.UpdateOne(rev).SetPayload([]byte(`{"Store":"2"}`)).SetSubjectKey("2").ExecX(ctx)
	require.NoError(t, moveEntry(ctx, c, in))
	require.Equal(t, "2", *c.HcmRevision.GetX(ctx, rev.ID).SubjectKey)
	require.Equal(t, in.Original.Subject, c.HcmPerDocket.Query().OnlyX(ctx).SubjectKey)
	assertTransferred(t, ctx, c, in)
}
