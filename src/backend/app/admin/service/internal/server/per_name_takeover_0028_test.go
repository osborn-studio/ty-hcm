// 接手、同名核查和原件核看必须引用同一个当前候选组。
package server_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0028TakeoverBasis 核对人接手后，用新绑定和原资料依据独立重建本次核查组。
func TestPER0028TakeoverBasis(t *testing.T) {
	a := takeoverFixture(t)
	a.revokeEntry0016(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	reviewer := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.takeover")).OnlyX(ctx)
	perDirect(t, a.fixture, float64(reviewer.UserID), "checkName")
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	// 原单依据先于接手，不能换成交接命令的摘要。
	db.HcmPerDocket.UpdateOne(a.docket).SetBasisDigest(strings.Repeat("b", 64)).AddVersion(1).ExecX(ctx)
	a.nameRow(t, "P0028")
	db.HcmPerReview.Update().SetPhotoState("AVAILABLE").ExecX(ctx)
	approvalConfirm(t, a.officer, a.in)
	a.assertNameGroup28(t)
}

// assertNameGroup28 读取实际候选、组代及已移交的办理记录，核实办理与核对凭据分离。
func (a *takeoverSample) assertNameGroup28(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	doc := db.HcmPerDocket.Query().OnlyX(ctx)
	r := db.HcmPerReview.Query().Where(hcmperreview.State("PENDING")).OnlyX(ctx)
	p := db.HcmPerPerson.GetX(ctx, *r.CandidateID)
	// 同名组保留历任经办和本人，绑定只认实际新经办。
	set := perstore.CandidateSet{Tenant: doc.TenantID, Book: doc.BookID, Revision: doc.RevisionID, Epoch: doc.MatchEpoch, Binding: doc.OwnerBindingID,
		Basis: doc.BasisDigest, Subject: doc.SubjectKey, Handlers: []string{"m1", "m2"}, Rows: []perstore.Candidate{
			{ID: p.ID, Version: p.Version, Person: p.PersonKey, Root: p.ID, RootVersion: p.Version, Owner: p.PersonKey, Photo: "AVAILABLE"}}}
	require.Equal(t, doc.BasisDigest, r.BasisDigest)
	require.Equal(t, set.Digest(), *r.SetDigest)
	require.Equal(t, doc.OwnerBindingID, r.BindingID)
	require.NotEqual(t, db.HcmPerInvolvement.Query().OnlyX(ctx).BasisDigest, *r.SetDigest)
}
