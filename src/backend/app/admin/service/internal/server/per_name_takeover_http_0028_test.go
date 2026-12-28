// 接手换人后同名整组按当前代重新派发，新核对人从 HTTP 看件交结论，新经办送审。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/directory"
)

// TestPER0028TakeoverHTTP 接手使旧组失效并重派，随后全流程仍从正式入口走通。
func TestPER0028TakeoverHTTP(t *testing.T) {
	x := startNameFormalWith0037(t, func(items []object) []object { return handoverCatalog16(nameCatalog28(items)) })
	x.store.Reviewers = directory.DispatchNameReviewers
	first := x.employ0037(t, formalApplicant0037{Name: "接手同名核对员工"})
	x.prepareApplicant0037(t, formalApplicant0037{Name: "接手同名核对员工"})
	d := x.register0037(t)
	v := x.fill0037(t, d)
	old := pendingNameReview28(t, x, d)
	require.Equal(t, first.PersonID, *old.CandidateID)
	next := takeoverOperator28(t, x, d)
	require.Same(t, next, v.reader)
	requireTakeoverReissued28(t, x, v)
}

// takeoverOperator28 撤销原经办范围，走正式接手入口完成新经办绑定。
func takeoverOperator28(t *testing.T, x *formal0037, d *ent.HcmPerDocket) *fixture {
	t.Helper()
	// 新经办由正式账号创建并只授予本单必需动作。
	next := x.approvalAgent(t, "entry", "verify", "upload", "withdraw")
	perDirect(t, x.fixture, x.account, "takeover")
	sample := &takeoverSample{approvalEnv: x.approvalEnv, docket: d}
	sample.revokeEntry0016(t)
	handler := nameHTTP28(x)
	next.http = handler
	r := x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)
	q := object{"caseId": fmt.Sprint(d.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "expectedVersion": fmt.Sprint(r.Version), "action": "TAKEOVER",
		"takeoverMemberId": configActor11(t, next).User.MembershipID, "reason": "经办失去门店范围"}
	approvalConfirm(t, x.checker, q)
	x.reader, x.maker = next, configActor11(t, next)
	return next
}

// requireTakeoverReissued28 验证旧组失效、新代派发、HTTP 结论及新经办送审。
func requireTakeoverReissued28(t *testing.T, x *formal0037, v *intake0035) {
	t.Helper()
	d := v.d
	rows := x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(d.RevisionID), hcmperreview.Kind("NAME")).Order(hcmperreview.ByID()).AllX(x.ctx)
	require.Len(t, rows, 2)
	require.Equal(t, "INVALID", rows[0].State)
	require.Equal(t, "PENDING", rows[1].State)
	doc := x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	// 新组按下一代次和当前经办重新派发。
	require.Equal(t, int32(doc.MatchEpoch), rows[1].Generation)
	require.Equal(t, doc.MatchEpoch, *rows[1].MatchEpoch)
	require.Equal(t, rows[0].Generation+1, rows[1].Generation)
	task := openSingleNameTask28(t, x)
	require.Equal(t, rows[1].ID, task.ReviewId)
	require.Len(t, task.Candidates, 1)
	require.NotEmpty(t, task.Originals)
	decideName28(t, x.checker, task)
	submitTakenOver28(t, v, doc, rows[1].ID)
}

// submitTakenOver28 接手后新经办按当前原单版本重新核验并送审。
func submitTakenOver28(t *testing.T, v *intake0035, doc *ent.HcmPerDocket, id int64) {
	t.Helper()
	sent := verifyEntrySubmit28(t, v, doc)
	require.Equal(t, "PENDING", sent["state"])
	got := v.db.Client.HcmPerReview.GetX(v.ctx, id)
	require.Equal(t, "PASSED", got.State)
	require.Equal(t, "DIFFERENT", *got.Verdict)
	require.Equal(t, doc.MatchEpoch, *got.MatchEpoch)
}
