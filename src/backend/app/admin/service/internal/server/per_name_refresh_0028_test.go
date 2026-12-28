// 审批前候选变化须升代重派，缺合格核对人补人后原单重试派发，员工端不显示同名。
package server_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	adminserver "go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/entgo/viewer"
)

// startNameRefresh28 启动带同名核对和接手目录的正式企业，可选是否预置核对人。
func startNameRefresh28(t *testing.T, reviewers bool) *formal0037 {
	t.Helper()
	t.Setenv(legacySwitch18, "1")
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	dir := t.TempDir()
	t.Setenv("PLAT_PER_SOURCE_DIR", dir)
	options := formalOptions0037{Extend: func(rows []object) []object {
		return handoverCatalog16(nameCatalog28(rows))
	}}
	f := personnelFixture(t, options.catalog0037)
	id, login := bindEditor(t, f)
	for _, action := range []string{"entry", per.ConfigLoad, "upload", "withdraw", "verify"} {
		perDirect(t, f, id, action)
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	book := f.db.Client.HcmBook.Query().OnlyX(ctx)
	a := approvalChecker(t, &matchEnv{"4001", f, perLoginHTTP(t, f, login), book, dir})
	perDirect(t, f, a.account, per.ConfigConfirm)
	if reviewers {
		perDirect(t, f, a.account, "checkName")
	}
	x := options.begin0037(t, a, ctx)
	x.store.Reviewers = directory.DispatchNameReviewers
	handler := adminserver.NewPersonnelHTTP(x.platform, x.db.Client, x.keys)
	x.platform.Materials = func(int64) data.SecretRepo { return x.store }
	x.http, x.reader.http, x.checker.http = handler, handler, handler
	return x
}

// verifyFields28 完成七项受控原件核验，审批前不依赖旧附件或未核记录。
func verifyFields28(t *testing.T, v *intake0035) {
	t.Helper()
	for _, field := range []per.PhotoField{per.IDType, per.IDName, per.IDNumber, per.IDExpiry, per.CardNumber, per.CardBank, per.CardHolder} {
		v.verifyField0037(t, field)
	}
}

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

// selfLogin28 由真实登记登录本人账号，核验员工端提示不泄露同名核对。
func selfLogin28(t *testing.T, x *formal0037) *fixture {
	t.Helper()
	return perLoginHTTP(t, x.fixture, object{"username": x.person.Login, "password": x.logins[x.person.Subject], "grant_type": "password"})
}

// employAfterReview0037 新增同名员工本身也先完成同名核对与正式审批，不能绕过候选流程。
func (x *formal0037) employAfterReview0037(t *testing.T, a formalApplicant0037) {
	t.Helper()
	x.prepareApplicant0037(t, a)
	d := x.register0037(t)
	v := x.fill0037(t, d)
	verifyFields28(t, v)
	require.Positive(t, decideNextName28(t, x))
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, v.checker, sent)
	ap := approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	x.arrive0037(t, v, ap)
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
	x := startNameRefresh28(t, true)
	x.employ0037(t, formalApplicant0037{Name: "同名核对员工"})
	x.prepareApplicant0037(t, formalApplicant0037{Name: "同名核对员工"})
	d := x.register0037(t)
	v := x.fill0037(t, d)
	verifyFields28(t, v)
	require.Equal(t, 1, decideNextName28(t, x))
	old := x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(d.RevisionID), hcmperreview.State("PASSED")).OnlyX(x.ctx)
	// 新增同名员工后旧结论即失效、保留证据并升代重派，未核清不能送审。
	x.employAfterReview0037(t, formalApplicant0037{Name: "同名核对员工", Subject: "verified-joiner-9", Login: "joiner9", Identity: document0037(9), Phone: "+8613900000009", Card: "000012345689"})
	require.Equal(t, "INVALID", x.db.Client.HcmPerReview.GetX(x.ctx, old.ID).State)
	require.NotNil(t, x.db.Client.HcmPerReview.GetX(x.ctx, old.ID).Verdict)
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

// revokeEntry28 通过真实直授入口收回原经办入职资格，模拟原经办已失权。
func revokeEntry28(t *testing.T, x *formal0037, d *ent.HcmPerDocket) {
	t.Helper()
	g := x.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.MembershipID(d.OwnerMember), hcmdirectgrant.ItemID("per.entry")).OnlyX(x.ctx)
	q := directRequest(t, x.fixture, float64(g.UserID), "REVOKE")
	q["recordId"], q["recordVersion"] = g.ID, g.Version
	directCommit(t, x.fixture, q)
}

// TestPER0028CandidateVersionReissueHTTP 候选版本变化后审批送审必须重新计算摘要、废旧组并升代重派。
func TestPER0028CandidateVersionReissueHTTP(t *testing.T) {
	x := startNameRefresh28(t, true)
	first := x.employ0037(t, formalApplicant0037{Name: "同名核对员工"})
	x.prepareApplicant0037(t, formalApplicant0037{Name: "同名核对员工"})
	d := x.register0037(t)
	v := x.fill0037(t, d)
	verifyFields28(t, v)
	require.Equal(t, 1, decideNextName28(t, x))
	old := x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(d.RevisionID), hcmperreview.Kind("NAME"), hcmperreview.State("PASSED")).OnlyX(x.ctx)
	// 仅推进候选档案版本而不新增候选，旧编号集合相同也不能沿用原结论。
	x.db.Client.HcmPerPerson.UpdateOneID(first.PersonID).AddVersion(1).ExecX(x.ctx)
	retry := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	require.Equal(t, "DRAFT", retry["state"])
	require.Equal(t, "INVALID", x.db.Client.HcmPerReview.GetX(x.ctx, old.ID).State)
	require.Equal(t, 1, countNameRows28(t, x, d.RevisionID, "PENDING"))
	require.Zero(t, x.db.Client.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).CountX(x.ctx))
	require.Equal(t, 1, decideNextName28(t, x))
	require.Equal(t, "PENDING", approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))["state"])
}

// TestPER0028NameRetryAfterTakeoverHTTP 原经办失权后由接手人原单重试，补人后仍只重派不放行。
func TestPER0028NameRetryAfterTakeoverHTTP(t *testing.T) {
	x := startNameRefresh28(t, false)
	perDirect(t, x.fixture, x.account, "takeover")
	x.employ0037(t, formalApplicant0037{Name: "同名核对员工"})
	x.prepareApplicant0037(t, formalApplicant0037{Name: "同名核对员工"})
	d := x.register0037(t)
	v := x.fill0037(t, d)
	oldReader := x.reader
	revokeEntry28(t, x, d)
	next := x.approvalAgent(t, "entry", "verify")
	next.http = x.reader.http
	r := x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)
	take := object{"caseId": fmt.Sprint(d.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "expectedVersion": fmt.Sprint(r.Version),
		"action": "TAKEOVER", "takeoverMemberId": configActor11(t, next).User.MembershipID, "reason": "原经办失去门店范围"}
	oldReader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 403)
	approvalConfirm(t, x.checker, take)
	// 接手人重新核验原件后，原经办仍失权且缺核对人时得到明确补人提示。
	x.reader = next
	v.d = x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	verifyFields28(t, v)
	oldReader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 403)
	out := next.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
	require.Equal(t, "PER_CONFLICT", out["reason"])
	require.Contains(t, out["message"], "补人")
	// 补入未参与接手的独立核对人后新经办重试只重派，核清前不进入审批。
	reviewer := reviewAgent28(t, x, "m4", "checkName")
	retry := approvalConfirm(t, next, approvalAction(v.draft, "SUBMIT"))
	require.Equal(t, "DRAFT", retry["state"])
	require.Equal(t, 1, countNameRows28(t, x, d.RevisionID, "PENDING"))
	require.Equal(t, 0, countNameRows28(t, x, d.RevisionID, "BLOCKED"))
	require.Positive(t, x.db.Client.HcmPerTaskPool.Query().Where(hcmpertaskpool.ClosedAtIsNil()).CountX(x.ctx))
	require.Equal(t, 1, decideNameClient28(t, x, reviewer))
	require.Equal(t, "PENDING", approvalConfirm(t, next, approvalAction(v.draft, "SUBMIT"))["state"])
}

// TestPER0028NameRetryAfterGrantHTTP 无合格核对人须明确提示补人，补人后原经办重试即可重派，核清前不放行。
func TestPER0028NameRetryAfterGrantHTTP(t *testing.T) {
	x := startNameRefresh28(t, false)
	x.employ0037(t, formalApplicant0037{Name: "同名核对员工"})
	x.prepareApplicant0037(t, formalApplicant0037{Name: "同名核对员工"})
	d := x.register0037(t)
	v := x.fill0037(t, d)
	verifyFields28(t, v)
	require.Equal(t, "BLOCKED", x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(d.RevisionID), hcmperreview.Kind("NAME")).OnlyX(x.ctx).State)
	require.Zero(t, x.db.Client.HcmPerTaskPool.Query().Where(hcmpertaskpool.ClosedAtIsNil()).CountX(x.ctx))
	out := x.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
	require.Equal(t, "PER_CONFLICT", out["reason"])
	require.Contains(t, out["message"], "补人")
	// 补上合格核对人后，原经办在原单重试只重派，不直接送审。
	perDirect(t, x.fixture, x.account, "checkName")
	retry := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	require.Equal(t, "DRAFT", retry["state"])
	require.Equal(t, 0, countNameRows28(t, x, d.RevisionID, "BLOCKED"))
	require.Equal(t, 1, countNameRows28(t, x, d.RevisionID, "PENDING"))
	require.Positive(t, x.db.Client.HcmPerTaskPool.Query().Where(hcmpertaskpool.ClosedAtIsNil()).CountX(x.ctx))
	require.Zero(t, x.db.Client.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).CountX(x.ctx))
	require.Equal(t, 1, decideNextName28(t, x))
	require.Equal(t, "PENDING", approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))["state"])
	// 员工端只看到访问状态，不出现同名、候选或核对提示。
	self := selfLogin28(t, x)
	status := self.call(t, "enterprise-personnel-entry/status", object{"caseId": fmt.Sprint(d.CaseID)}, 200)
	raw := fmt.Sprint(status)
	for _, word := range []string{"同名", "候选", "核对"} {
		require.False(t, strings.Contains(raw, word), raw)
	}
}
