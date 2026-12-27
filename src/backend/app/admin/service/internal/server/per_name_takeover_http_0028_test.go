// 接手换人后同名整组按当前代重新派发，新核对人从 HTTP 看件交结论，新经办送审。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	adminserver "go-wind-admin/app/admin/service/internal/server"
)

// TestPER0028TakeoverHTTP 接手使旧组失效并重派，随后全流程仍从正式入口走通。
func TestPER0028TakeoverHTTP(t *testing.T) {
	x := startNameFormalWith0037(t, func(items []object) []object { return handoverCatalog16(nameCatalog28(items)) })
	x.store.Reviewers = directory.DispatchNameReviewers
	first := x.employ0037(t, formalApplicant0037{Name: "接手同名核对员工"})
	x.prepareApplicant0037(t, formalApplicant0037{Name: "接手同名核对员工"})
	d := x.register0037(t)
	v := x.fill0037(t, d)
	old := x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(d.RevisionID), hcmperreview.Kind("NAME")).OnlyX(x.ctx)
	require.Equal(t, "PENDING", old.State)
	require.Equal(t, first.PersonID, *old.CandidateID)
	// 新经办由正式账号创建并只授予本单必需动作。
	next := x.approvalAgent(t, "entry", "verify", "upload", "withdraw")
	perDirect(t, x.fixture, x.account, "takeover")
	sample := &takeoverSample{approvalEnv: x.approvalEnv, docket: d}
	sample.revokeEntry0016(t)
	handler := adminserver.NewPersonnelHTTP(x.platform, x.db.Client, x.keys)
	x.platform.Materials = func(int64) data.SecretRepo { return x.store }
	x.http, x.reader.http, x.checker.http, next.http = handler, handler, handler, handler
	r := x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)
	q := object{"caseId": fmt.Sprint(d.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "expectedVersion": fmt.Sprint(r.Version), "action": "TAKEOVER",
		"takeoverMemberId": configActor11(t, next).User.MembershipID, "reason": "经办失去门店范围"}
	approvalConfirm(t, x.checker, q)
	x.reader, x.maker = next, configActor11(t, next)
	require.Same(t, next, v.reader)
	// 旧组作废且保留原结论位置，新组按下一代次和当前经办重新派发。
	rows := x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(d.RevisionID), hcmperreview.Kind("NAME")).Order(hcmperreview.ByID()).AllX(x.ctx)
	require.Len(t, rows, 2)
	require.Equal(t, "INVALID", rows[0].State)
	require.Equal(t, "PENDING", rows[1].State)
	doc := x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	require.Equal(t, int32(doc.MatchEpoch), rows[1].Generation)
	require.Equal(t, doc.MatchEpoch, *rows[1].MatchEpoch)
	require.Equal(t, rows[0].Generation+1, rows[1].Generation)
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 1)
	require.Equal(t, rows[1].ID, page.Items[0].ReviewId)
	task := nameTask28(t, x.checker, page.Items[0].ReviewId)
	require.Len(t, task.Candidates, 1)
	require.NotEmpty(t, task.Originals)
	decideName28(t, x.checker, task)
	// 接手后的新经办按当前原单版本重新核验并送审。
	v.d = x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	v.readDraft0037(t)
	for _, field := range []per.PhotoField{per.IDType, per.IDName, per.IDNumber, per.IDExpiry, per.CardNumber, per.CardBank, per.CardHolder} {
		v.verifyField0037(t, field)
	}
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	require.Equal(t, "PENDING", sent["state"])
	got := x.db.Client.HcmPerReview.GetX(x.ctx, rows[1].ID)
	require.Equal(t, "PASSED", got.State)
	require.Equal(t, "DIFFERENT", *got.Verdict)
	// 旧任务列表只保留新任务，新任务带原件清单回读。
	require.Equal(t, doc.MatchEpoch, *got.MatchEpoch)
}
