// 判定后撤权，送审、终审和已经亲验的生效确认都须补核并回到原步。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
)

// TestPER0028ReviewerRevokedHTTP 撤销已核结论的资格后，其他合格人员不能替旧人背书。
func TestPER0028ReviewerRevokedHTTP(t *testing.T) {
	for _, stage := range []string{"SUBMIT", "APPROVE", "DISPATCH"} {
		t.Run(stage, func(t *testing.T) { revokedStage28(t, stage) })
	}
}

// revokedStage28 每次使用独立企业，候选不变，只有实际核对人失权。
func revokedStage28(t *testing.T, stage string) {
	t.Helper()
	x, v := reviewedEntry28(t)
	if stage == "SUBMIT" {
		revokeAndRetry28(t, x, approvalAction(v.draft, stage))
	}
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	// 撤权后重新核看原件，避免由旧核看回执提前阻断。
	if stage == "APPROVE" {
		revokeCheckName28(t, x)
		reviewer := reviewAgent28(t, x, "m4", "checkName")
		v.view(t, v.checker, sent)
		retryRevoked28(t, x, reviewer, approvalAction(sent, stage))
	} else {
		v.view(t, v.checker, sent)
	}
	ap := approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	require.Equal(t, "APPROVED", ap["state"])
	if stage == "DISPATCH" {
		revokedArrival28(t, x, v, ap)
	}
}

// revokedArrival28 核实亲验仍有效，补核不能创建第二条批准或提前确认。
func revokedArrival28(t *testing.T, x *formal0037, v *intake0035, ap object) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	d := db.HcmPerDocket.GetX(ctx, v.d.ID)
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: d, before: db.HcmRevision.GetX(ctx, d.RevisionID)}
	a := &registeredExecution{takeoverSample: sample, ready: ap}
	report, check := a.formalVisit0037(t, v)
	revokeAndRetry28(t, x, entryAction(ap, "DISPATCH"))
	require.Zero(t, db.HcmPerArrivalCheck.Query().Where(hcmperarrivalcheck.RevisionID(d.RevisionID)).CountX(ctx))
	a.applyAdded16(t, x.added0037())
	a.checkConfirmation42(t, report, check)
	x.employed0040(t, d.ID)
}

// revokeAndRetry28 以真实直授撤权和补人，核对旧结论、旧证据、组代和停留步骤。
func revokeAndRetry28(t *testing.T, x *formal0037, q object) {
	t.Helper()
	revokeCheckName28(t, x)
	reviewer := reviewAgent28(t, x, "m4", "checkName")
	retryRevoked28(t, x, reviewer, q)
}

// retryRevoked28 按原步骤确认，检查补核不会推进或重复批准。
func retryRevoked28(t *testing.T, x *formal0037, reviewer *fixture, q object) {
	t.Helper()
	f := x.reader
	if q["action"] == "APPROVE" {
		f = x.checker
	}
	out := approvalConfirm(t, f, q)
	require.Equal(t, out["state"], f.call(t, approvalPath+"change", q, 200)["state"])
	states := map[string]string{"SUBMIT": "DRAFT", "APPROVE": "PENDING", "DISPATCH": "APPROVED"}
	require.Equal(t, states[q["action"].(string)], out["state"])
	// 检查新核对人收到的任务确是旧组的下一代。
	page := nameTaskPage28(t, reviewer.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 1)
	item := page.Items[0]
	d := x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.RevisionID(item.RevisionId)).OnlyX(x.ctx)
	rows := nameRows28(t, x, d)
	require.Len(t, rows, 2)
	require.Equal(t, "INVALID", rows[0].State)
	require.Equal(t, "DIFFERENT", *rows[0].Verdict)
	require.Equal(t, rows[0].Generation+1, rows[1].Generation)
	require.Equal(t, rows[1].ID, item.ReviewId)
	decideName28(t, reviewer, nameTask28(t, reviewer, item.ReviewId))
}

// reviewedEntry28 在核对人的资格有效期间取得实际异人结论。
func reviewedEntry28(t *testing.T) (*formal0037, *intake0035) {
	t.Helper()
	x, _ := startNameEnv28(t, nameCatalog28)
	name := "核对资格变动"
	x.employ0037(t, formalApplicant0037{Name: name})
	x.prepareApplicant0037(t, formalApplicant0037{Name: name})
	d := x.register0037(t)
	v := x.fill0037(t, d)
	verifyPhotoFields28(t, v)
	decideRevision28(t, x, d.RevisionID)
	return x, v
}
