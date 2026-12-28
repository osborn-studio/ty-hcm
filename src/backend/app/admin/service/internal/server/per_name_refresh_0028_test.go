// 送审、终审、生效前重算同名组，缺核对人时原经办和接手人都能原单补派。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"testing"
)

// decideNextName28 通过名称任务 HTTP 逐件核看后交异人结论，返回处理的任务数。
func decideNextName28(t *testing.T, x *formal0037) int {
	t.Helper()
	return decideNameClient28(t, x, x.checker)
}

// decideNameClient28 由指定独立核对人从 HTTP 完成当前全部待核任务。
func decideNameClient28(t *testing.T, x *formal0037, reviewer *fixture) int {
	t.Helper()
	page := nameTaskPage28(t, reviewer.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	for _, item := range page.Items {
		task := nameTask28(t, reviewer, item.ReviewId)
		decideName28(t, reviewer, task)
	}
	return len(page.Items)
}

// countNameRows28 读取当前修订某一状态的同名核对行数，不插入任何核对记录。
func countNameRows28(t *testing.T, x *formal0037, revision int64, states ...string) int {
	t.Helper()
	q := x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(revision), hcmperreview.Kind("NAME"))
	if len(states) > 0 {
		q.Where(hcmperreview.StateIn(states...))
	}
	return q.CountX(x.ctx)
}

// TestPER0028ApprovalNameReissueHTTP 审批前新增同名员工时旧结论失效、证据保留并升代重派，全部核清后才能送审。
func TestPER0028ApprovalNameReissueHTTP(t *testing.T) {
	x, _ := startNameEnv28(t, nameCatalog28)
	x.employ0037(t, formalApplicant0037{Name: "同名核对员工"})
	x.prepareApplicant0037(t, formalApplicant0037{Name: "同名核对员工"})
	d := x.register0037(t)
	v := x.fill0037(t, d)
	verifyPhotoFields28(t, v)
	require.Equal(t, 1, decideNextName28(t, x))
	old := x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(d.RevisionID), hcmperreview.Kind("NAME"), hcmperreview.State("PASSED")).OnlyX(x.ctx)
	// 新增同名员工后旧结论即失效、保留证据并升代重派，未核清不能送审。
	employSameName28(t, x, "同名核对员工")
	require.Equal(t, "INVALID", x.db.Client.HcmPerReview.GetX(x.ctx, old.ID).State)
	require.Equal(t, "DIFFERENT", *x.db.Client.HcmPerReview.GetX(x.ctx, old.ID).Verdict)
	require.Equal(t, 2, countNameRows28(t, x, d.RevisionID, "PENDING"))
	require.Equal(t, int32(x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID).MatchEpoch), x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(d.RevisionID), hcmperreview.Kind("NAME"), hcmperreview.State("PENDING")).FirstX(x.ctx).Generation)
	blocked := x.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
	require.Equal(t, "PER_CONFLICT", blocked["reason"])
	require.Zero(t, x.db.Client.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).CountX(x.ctx))
	require.Equal(t, 2, decideNextName28(t, x))
	require.Equal(t, "PENDING", approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))["state"])
}

// reviewAgent28 创建独立核对账号并授予指定动作，避免与接手人或原经办重合。
func reviewAgent28(t *testing.T, x *formal0037, person string, permissions ...string) *fixture {
	t.Helper()
	registerPerson(t, person)
	in := editorInput(t, x.fixture)
	data := in["directory"].(object)["data"].(object)
	data["username"], in["personKey"] = "reviewer_"+person, person
	x.call(t, editorPath+"/preview", in, 200)
	id := x.call(t, editorPath+"/apply", in, 200)["id"]
	for _, action := range permissions {
		perDirect(t, x.fixture, id, action)
	}
	login := object{"username": data["username"], "password": data["password"], "grant_type": "password"}
	client := perLoginHTTP(t, x.fixture, login)
	client.http = x.reader.http
	return client
}

// TestPER0028CandidateVersionReissueHTTP 归并推进档案版本和根归属，原候选号不变仍须重核。
func TestPER0028CandidateVersionReissueHTTP(t *testing.T) {
	x, _ := startNameEnv28(t, func(rows []object) []object { return pairCatalog29(nameCatalog28(rows)) })
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	x.prepareApplicant0037(t, formalApplicant0037{Name: a.DisplayName}.applicant0037(3))
	d := x.register0037(t)
	v := x.fill0037(t, d)
	verifyPhotoFields28(t, v)
	require.Equal(t, 1, decideNextName28(t, x))
	old := onlyNameReview28(t, x, d)
	// 用正式合并推进候选版次，不手改人员行或核对结论。
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "候选档案归并", "requestId": rand.Text()}
	require.Equal(t, "APPLIED", pairApply29(t, x, q)["execution"])
	require.Greater(t, x.db.Client.HcmPerPerson.GetX(x.ctx, a.ID).Version, a.Version)
	require.Equal(t, "INVALID", x.db.Client.HcmPerReview.GetX(x.ctx, old.ID).State)
	checkVersionRetry28(t, x, v, *old.CandidateID)
}

// checkVersionRetry28 核对新旧编号相同且原审批尚未启动，补核后才可送审。
func checkVersionRetry28(t *testing.T, x *formal0037, v *intake0035, id int64) {
	t.Helper()
	rows := activeNameRows28(t, x, v.d.RevisionID)
	require.Len(t, rows, 1)
	require.Equal(t, id, *rows[0].CandidateID)
	require.Equal(t, "PENDING", rows[0].State)
	x.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
	require.Equal(t, "DRAFT", x.db.Client.HcmRevision.GetX(x.ctx, v.d.RevisionID).ApprovalState)
	require.Zero(t, x.db.Client.HcmTask.Query().Where(hcmtask.RevisionID(v.d.RevisionID)).CountX(x.ctx))
	require.Equal(t, 1, decideNextName28(t, x))
	require.Equal(t, "PENDING", approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))["state"])
}

// TestPER0028FinalNewPersonHTTP 送审后才新增候选时，终审只能先重派，原审批仍待办。
func TestPER0028FinalNewPersonHTTP(t *testing.T) {
	x, _ := startNameEnv28(t, nameCatalog28)
	name := "终审新增同名员工"
	x.prepareApplicant0037(t, formalApplicant0037{Name: name})
	d := x.register0037(t)
	v := x.fill0037(t, d)
	sent := verifyEntrySubmit28(t, v, x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID))
	// 另一份入职完成时，原单已经在审批中。
	x.employ0037(t, formalApplicant0037{Name: name, Subject: "verified-joiner-2", Login: "joiner2", Identity: document0037(2), Phone: "+8613900000001", Card: "000012345679"})
	x.platform.Materials = func(int64) data.SecretRepo { return v.store }
	require.Equal(t, "PENDING", x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID).ApprovalState)
	require.Equal(t, 1, countNameRows28(t, x, d.RevisionID, "PENDING"))
	v.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 409)
	decideRevision28(t, x, d.RevisionID)
	v.view(t, v.checker, sent)
	ap := approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	require.Equal(t, "APPROVED", ap["state"])
	x.arrive0037(t, v, ap)
}

// TestPER0028NameRetryAfterTakeoverHTTP 原经办失权后只允许接手人在原单补人重派。
func TestPER0028NameRetryAfterTakeoverHTTP(t *testing.T) {
	retryMissing28(t, true)
}

// TestPER0028NameRetryAfterGrantHTTP 原经办仍在时补上独立核对人后原单重试。
func TestPER0028NameRetryAfterGrantHTTP(t *testing.T) {
	retryMissing28(t, false)
}

// retryMissing28 以正式权限变动制造无核对人状态，员工端只显示本人提交状态。
func retryMissing28(t *testing.T, takeover bool) {
	t.Helper()
	x, h := startNameEnv28(t, func(rows []object) []object { return handoverCatalog16(nameCatalog28(rows)) })
	revokeCheckName28(t, x)
	x.employ0037(t, formalApplicant0037{Name: "同名核对员工"})
	x.prepareApplicant0037(t, formalApplicant0037{Name: "同名核对员工"})
	d := x.register0037(t)
	v := x.fill0037(t, d)
	requireEmployeeNoNameHint28(t, x, d, h)
	// 接手后原经办不能继续重派。
	if takeover {
		old := x.reader
		takeoverOperator28(t, x, d)
		old.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 403)
	}
	v.d = x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	v.readDraft0037(t)
	verifyPhotoFields28(t, v)
	retryBlocked28(t, x, v, takeover)
}

// retryBlocked28 补人前明确受阻且无任务，补人后重试只派核对，核清才送审。
func retryBlocked28(t *testing.T, x *formal0037, v *intake0035, takeover bool) {
	t.Helper()
	d := v.d
	require.Equal(t, 1, countNameRows28(t, x, d.RevisionID, "BLOCKED"))
	require.Zero(t, x.db.Client.HcmPerTaskPool.Query().Where(hcmpertaskpool.ClosedAtIsNil()).CountX(x.ctx))
	direct := x.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "REDISPATCH"), 409)
	require.Contains(t, direct["message"], "补人")
	out := x.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
	require.Equal(t, "PER_CONFLICT", out["reason"])
	require.Contains(t, out["message"], "补人")
	// 接手人及指派人均不作为本次新增的独立核对人。
	reviewer := x.checker
	if takeover {
		reviewer = reviewAgent28(t, x, "m4", "checkName")
	} else {
		perDirect(t, x.fixture, x.account, "checkName")
	}
	finishBlocked28(t, v, reviewer)
}

// finishBlocked28 补派必须产生唯一可用池，原单仍是草稿并保留全部旧证据。
func finishBlocked28(t *testing.T, v *intake0035, reviewer *fixture) {
	t.Helper()
	d := v.d
	retry := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	require.Equal(t, "DRAFT", retry["state"])
	rows := v.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(d.RevisionID), hcmperreview.Kind("NAME"), hcmperreview.StateNEQ("INVALID")).AllX(v.ctx)
	require.Len(t, rows, 1)
	require.Equal(t, "PENDING", rows[0].State)
	require.Equal(t, d.MatchEpoch+1, *rows[0].MatchEpoch)
	require.Equal(t, 1, v.db.Client.HcmPerTaskPool.Query().Where(hcmpertaskpool.ClosedAtIsNil()).CountX(v.ctx))
	require.Zero(t, v.db.Client.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).CountX(v.ctx))
	// 逐件核看并交结论后才生成审批待办。
	decideName28(t, reviewer, nameTask28(t, reviewer, rows[0].ID))
	require.Equal(t, "PENDING", approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))["state"])
}
