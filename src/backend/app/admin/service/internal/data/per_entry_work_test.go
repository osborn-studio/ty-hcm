// 原账号、误开移交和到期处理均要重读已核旧档的真实工作。
package data

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// workingAlias23 在已核旧档下建立真实工作，根本身没有任职记录。
func workingAlias23(ctx context.Context, c *ent.Client, subject, zone string) *ent.HcmPerEmployment {
	root := profilePerson(ctx, c, subject, nil)
	alias := profilePerson(ctx, c, subject+"-old", &root.ID)
	return profileEmployment(ctx, c, alias.ID, zone)
}

// TestPER0023OwnerWork 不能把已在职的原账号设成到期可收回的专号。
func TestPER0023OwnerWork(t *testing.T) {
	ctx, c := entryDB(t)
	in := entryFixture(ctx, c)
	knownOwner(ctx, c, &in)
	workingAlias23(ctx, c, in.Subject, "UTC")
	acceptEntry(t, ctx, c, in)
	require.False(t, c.HcmPerEntryAccess.Query().OnlyX(ctx).Dedicated)
}

// TestPER0023TransferWorking 共用底层移交路径也要拒绝有工作的旧主体。
func TestPER0023TransferWorking(t *testing.T) {
	ctx, c, a := activationFixture(t)
	in := verifiedTransfer(ctx, c, a)
	workingAlias23(ctx, c, in.PreviousSubject, "Asia/Shanghai")
	require.Error(t, moveEntry(ctx, c, in))
	require.Equal(t, "PENDING", c.HcmPerEntryAccess.GetX(ctx, in.Previous.Access).State)
}

// TestPER0024AliasWork 没有附带在职提示，实际工作仍阻止停用。
func TestPER0024AliasWork(t *testing.T) {
	ctx, c, k := cancelledEntry(t)
	r := c.HcmPerEntryAccess.GetX(ctx, k.Access)
	key := c.HcmPersonBinding.GetX(ctx, *r.BindingID).PersonKey
	workingAlias23(ctx, c, key, "UTC")
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	require.NoError(t, ExpireEntry(ctx, tx, k))
	require.NoError(t, tx.Commit())
	require.Equal(t, k.Epoch, c.HcmAccountEpoch.GetX(ctx, r.UserID).Version)
	require.Equal(t, "NORMAL", string(*c.User.GetX(ctx, k.User).Status))
}

// TestPER0023DraftSource 来源稿按修订里核定的门店识别，不能用登记主体掩盖不同门店。
func TestPER0023DraftSource(t *testing.T) {
	ctx, c := entryDB(t)
	v := issueDraft(ctx, c)
	c.HcmRevision.UpdateOneID(v.Revision).SetPayload([]byte(`{"Store":"9"}`)).ExecX(ctx)
	_, err := issueTx(ctx, c, v, issueReceipt)
	require.Error(t, err)
	require.Zero(t, c.HcmPerRegistration.Query().CountX(ctx))
	// 同一来源稿的作用对象和门店一致时可以受理。
	c.HcmRevision.UpdateOneID(v.Revision).SetPayload([]byte(`{"Store":"2"}`)).SetSubjectKey("2").ExecX(ctx)
	id, err := issueTx(ctx, c, v, issueReceipt)
	require.NoError(t, err)
	require.Equal(t, v.Registration.Case, id)
}
