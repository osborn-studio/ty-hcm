// 原账号复用、停用来源与预发登记核验。
package data

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// knownOwner 复用一份由平台核过的自然人关联。
func knownOwner(ctx context.Context, c *ent.Client, in *EntryRegistration) {
	u := c.User.Create().SetTenantID(in.Tenant).SetStatus("NORMAL").SetUsername(in.Login).SaveX(ctx)
	m := c.Membership.Create().SetTenantID(in.Tenant).SetUserID(u.ID).SetIsPrimary(true).SetStatus("ACTIVE").SaveX(ctx)
	c.HcmAccountEpoch.Create().SetID(int64(u.ID)).SaveX(ctx)
	b := c.HcmPersonBinding.Create().SetUserID(int64(u.ID)).SetPersonKey(in.Subject).SetEvidenceRef("confirmed").SetBoundAt(in.At).SaveX(ctx)
	in.Owner = &EntryOwner{User: u.ID, Member: m.ID, Binding: b.ID, Epoch: 1}
	in.Login, in.Name = "", ""
}

// TestPER0023Owner 在职原账号不重建、不换密，入口跟随已核绑定。
func TestPER0023Owner(t *testing.T) {
	ctx, c := entryDB(t)
	in := entryFixture(ctx, c)
	knownOwner(ctx, c, &in)
	profileEmployment(ctx, c, profilePerson(ctx, c, in.Subject, nil).ID, "UTC")
	// 换绑后不能凭旧证据受理。
	in.Owner.Binding++
	rejectEntry(t, ctx, c, in)
	in.Owner.Binding--
	acceptEntry(t, ctx, c, in)
	e := c.HcmPerEntryAccess.Query().OnlyX(ctx)
	require.Equal(t, in.Owner.Binding, *e.BindingID)
	require.False(t, e.Dedicated)
	require.Equal(t, "WRITABLE", e.State)
	require.Equal(t, 1, c.User.Query().CountX(ctx))
	require.Zero(t, c.UserCredential.Query().CountX(ctx))
}

// rejectEntry 原账号核验不通过时整体回滚。
func rejectEntry(t *testing.T, ctx context.Context, c *ent.Client, in EntryRegistration) {
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	_, err = RegisterEntry(ctx, tx, in)
	require.ErrorIs(t, err, accountwrite.ErrForbidden)
	require.NoError(t, tx.Rollback())
	require.Zero(t, c.HcmPerEntryAccess.Query().CountX(ctx))
}

// TestPER0023Reopen 不明原因及额外封禁拒绝，已核离职恢复专号并升代。
func TestPER0023Reopen(t *testing.T) {
	ctx, c := entryDB(t)
	in := entryFixture(ctx, c)
	knownOwner(ctx, c, &in)
	c.User.UpdateOneID(in.Owner.User).SetStatus("DISABLED").ExecX(ctx)
	rejectEntry(t, ctx, c, in)
	source := EntryStop{Kind: "EXIT", Source: 51, Epoch: 1, From: in.At}
	setStops(t, c, in, []EntryStop{source, {Kind: "OTHER", Source: 52, Epoch: 1, From: in.At}})
	rejectEntry(t, ctx, c, in)
	// 停用来源须同时核清。
	setStops(t, c, in, []EntryStop{source})
	acceptEntry(t, ctx, c, in)
	e := c.HcmPerEntryAccess.Query().OnlyX(ctx)
	require.True(t, e.Dedicated)
	require.Equal(t, int64(2), e.Epoch)
	require.Equal(t, "NORMAL", string(*c.User.Query().OnlyX(ctx).Status))
}

// setStops 构造平台停用证据，不连接其他身份系统。
func setStops(t *testing.T, c *ent.Client, in EntryRegistration, stops []EntryStop) {
	raw, err := json.Marshal(stops)
	require.NoError(t, err)
	c.HcmAccountEpoch.UpdateOneID(int64(in.Owner.User)).SetStopSources(raw).ExecX(t.Context())
}

// TestPER0023Preassigned 预发号可原地受理，不能生成第二个登记。
func TestPER0023Preassigned(t *testing.T) {
	ctx, c := entryDB(t)
	in := entryFixture(ctx, c)
	pre := c.HcmPerRegistration.Create().SetTenantID(int64(in.Tenant)).SetIssueBookID(in.Book).SetIssuerMember(int64(in.Issuer)).
		SetSubjectKey(in.Key).SetRegKey(in.Key).SetScopeDigest(in.ScopeDigest).SetState("ISSUED").SaveX(ctx)
	acceptEntry(t, ctx, c, in)
	row := c.HcmPerRegistration.Query().OnlyX(ctx)
	require.Equal(t, pre.ID, row.ID)
	require.Equal(t, "ACCEPTED", row.State)
	require.Equal(t, int64(2), row.Version)
}
