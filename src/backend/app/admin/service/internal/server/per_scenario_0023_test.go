// P78 草稿遇重名时不得开户，改用可用登录名才能发起。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
	"strings"
	"testing"
)

// TestPER0023TakenLogin 真实经办提交被占用的登录名，不得提前改变原稿或登记。
func TestPER0023TakenLogin(t *testing.T) {
	a := rosterFixture(t)
	q := registration23(t, a)
	hr := configActor11(t, a.reader)
	c, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := c.HcmRevision.GetX(ctx, q.Issue.Revision)
	q.Issue.Registration.Login = *c.User.GetX(ctx, uint32(a.account.(float64))).Username
	var plan service.IssuedTerms
	plan.Offer.Company, plan.Offer.Store, plan.Offer.Start, plan.Offer.Amount = "co1", 4001, q.Issue.Start, "10111.11"
	store := offerStore23(t)
	q.Seal = plan.Seal(store, q.Issue)
	// 同一原稿的受理结果与开户同事务，要允许另选登录名重新提交。
	_, err := hr.RegisterEntry(t.Context(), q)
	require.ErrorIs(t, err, accountwrite.ErrConflict)
	require.ErrorContains(t, err, "登录名重复")
	checkDraft23(t, a, r.Version)
	q.Issue.Registration.Login, q.Issue.Registration.BodyDigest, q.Source.RequestId = "another23", strings.Repeat("c", 64), rand.Text()
	q.Seal = plan.Seal(store, q.Issue)
	_, err = hr.RegisterEntry(t.Context(), q)
	require.NoError(t, err)
	checkRegistration23(t, a)
}

// checkDraft23 占名后不留用户入口、单据密文、登记或通知。
func checkDraft23(t *testing.T, a *approvalEnv, version int64) {
	t.Helper()
	c, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := c.HcmRevision.Query().OnlyX(ctx)
	require.Equal(t, "DRAFT", r.ApprovalState)
	require.Equal(t, version, r.Version)
	require.Zero(t, c.HcmPerRegistration.Query().CountX(ctx))
	require.Zero(t, c.HcmPerEntryAccess.Query().CountX(ctx))
	require.Zero(t, c.HcmPerDelivery.Query().CountX(ctx))
	require.Zero(t, c.HcmPerSecret.Query().CountX(ctx))
}
