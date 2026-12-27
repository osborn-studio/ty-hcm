// 保留档被命中时，同根的旧档不能藏起仍在任职的主店。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0016RootNames 只命中保留档，异名旧档在二店仍有主职。
func TestPER0016RootNames(t *testing.T) {
	a, q := reopenedTake16(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	root := db.HcmPerPerson.Query().Where(hcmperperson.PersonNo("P0008")).OnlyX(ctx)
	prior := a.nameCandidate(t, "P0010")
	a.otherPrimary16(t, prior)
	db.HcmPerPerson.UpdateOne(prior).SetDisplayName("归并前姓名").SetState("MERGED").SetCanonicalID(root.ID).AddVersion(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"preview", q, 403)
	// 二店获权可以继续接手，旧档是归属依据，不重复派发核对。
	grant := directRequest(t, a.fixture, a.account, "GRANT")
	grant["objectId"], grant["itemId"] = "b", "per.entry"
	directCommit(t, a.fixture, grant)
	approvalConfirm(t, a.officer, q)
	row := db.HcmPerReview.Query().Where(hcmperreview.Generation(2)).OnlyX(ctx)
	if row.CandidateID == nil || *row.CandidateID != root.ID {
		t.Fatal("归并前旧档被当作独立候选重派")
	}
}
