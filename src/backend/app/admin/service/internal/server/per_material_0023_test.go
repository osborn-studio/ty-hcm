// 实际草稿发单时，命令、企业与账套由授权办理过程填入。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPER0023CommandMaterial 发单密封不得从开户前的输入取得命令号和租户。
func TestPER0023CommandMaterial(t *testing.T) {
	a := rosterFixture(t)
	q := registration23(t, a)
	hr := configActor11(t, a.reader)
	require.Zero(t, q.Issue.Registration.Command)
	require.Zero(t, q.Issue.Registration.Tenant)
	var plan service.IssuedTerms
	plan.Offer.Company, plan.Offer.Store, plan.Offer.Start, plan.Offer.Amount = "co1", 4001, q.Issue.Start, "12987.85"
	q.Seal = plan.Seal(offerStore23(t), q.Issue)
	id, err := hr.RegisterEntry(t.Context(), q)
	require.NoError(t, err)
	require.Equal(t, q.Issue.Registration.Case, id)
	// 未知提交重放不能生成第二份工资安排或资料用途。
	again, err := hr.RegisterEntry(t.Context(), q)
	require.NoError(t, err)
	require.Equal(t, id, again)
	checkRegistration23(t, a)
	checkOffer23(t, a, plan)
}

// offerStore23 只登记本次合成安排所需的独立用途。
func offerStore23(t *testing.T) data.SecretRepo {
	t.Helper()
	key := per.EnvelopeKeys{Tenant: 1, Version: 1}
	rand.Read(key.MatchKey[:])
	rand.Read(key.SealKey[:])
	key.SealCheck, key.MatchCheck = key.Checks()
	keys, err := data.NewSecretKeys([]data.SecretKey{{Keys: key, Item: "OFFER"}})
	require.NoError(t, err)
	return data.SecretRepo{Keys: keys}
}

// checkOffer23 核准引用、实际命令和通知来源一致，表单不含金额。
func checkOffer23(t *testing.T, a *approvalEnv, plan service.IssuedTerms) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	secret := db.HcmPerSecret.Query().OnlyX(ctx)
	use := db.HcmPerRetention.Query().OnlyX(ctx)
	delivery := db.HcmPerDelivery.Query().OnlyX(ctx)
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	require.Equal(t, secret.ID, use.SecretID)
	require.Equal(t, "OFFER", secret.Item)
	require.NotNil(t, secret.CommandID)
	require.Equal(t, delivery.CommandID, *secret.CommandID)
	require.NotContains(t, string(d.Form), plan.Offer.Amount)
}

// TestPER0023ForeignOffer 入口尚未分配的字段允许留空，非空时必须指向实际登记的企业和账套。
func TestPER0023ForeignOffer(t *testing.T) {
	for _, tc := range []struct {
		label  string
		tenant uint32
		book   int64
	}{{"企业", 78, 0}, {"账套", 0, 89}} {
		t.Run(tc.label, func(t *testing.T) {
			a := rosterFixture(t)
			q := registration23(t, a)
			// 只替换密封计划，实际提交的开户命令仍属于本账套。
			prior := q.Issue
			prior.Registration.Tenant, prior.Registration.Book = tc.tenant, tc.book
			var plan service.IssuedTerms
			plan.Offer.Company, plan.Offer.Store, plan.Offer.Start, plan.Offer.Amount = "co1", 4001, q.Issue.Start, "12987.85"
			q.Seal = plan.Seal(offerStore23(t), prior)
			_, err := configActor11(t, a.reader).RegisterEntry(t.Context(), q)
			require.Error(t, err)
			ctx := viewer.NewSystemViewerContext(t.Context())
			require.Zero(t, a.db.Client.HcmPerSecret.Query().CountX(ctx))
			require.Zero(t, a.db.Client.HcmPerRegistration.Query().CountX(ctx))
		})
	}
}
