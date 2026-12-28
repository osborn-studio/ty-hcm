// 候选或本人资料变化后，旧同名结论作废并在正式入口重新派发。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	nethttp "net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	adminserver "go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
)

// TestPER0028NewPersonHTTP 既有结论在新增同名员工后作废并重派整组，随后仍可完成送审。
func TestPER0028NewPersonHTTP(t *testing.T) {
	x, handler := startNameEnv28(t, nameCatalog28)
	name := "新增同名核对员工"
	first := x.employ0037(t, formalApplicant0037{Name: name})
	x.prepareApplicant0037(t, formalApplicant0037{Name: name})
	d := x.register0037(t)
	v := x.fill0037(t, d)
	old := pendingNameReview28(t, x, d)
	require.Equal(t, first.PersonID, *old.CandidateID)
	requireEmployeeNoNameHint28(t, x, d, handler)
	decideRevision28(t, x, d.RevisionID)
	// 正式办理第三位同名员工后，第二位在办单的旧异人结论不能继续沿用。
	employSameName28(t, x, name)
	rows := nameRows28(t, x, d)
	require.Len(t, rows, 3)
	require.Equal(t, "INVALID", rows[0].State)
	require.NotNil(t, rows[0].Verdict)
	requireReissuedRow28(t, x, d, rows[1])
	require.Equal(t, "PENDING", rows[2].State)
	// 新一代整组逐人重新核对，再完成原经办送审。
	decideRevision28(t, x, d.RevisionID)
	sent := verifyEntrySubmit28(t, v, x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID))
	require.Equal(t, "PENDING", sent["state"])
}

// employSameName28 通过正式办理完成第三位同名员工建档，途中同名任务也走 HTTP 结论。
func employSameName28(t *testing.T, x *formal0037, name string) {
	t.Helper()
	// 第三位同名员工使用独立人员键和证件，不占用未到岗的第二位编号。
	app := formalApplicant0037{Name: name, Subject: "verified-joiner-3", Login: "joiner3", Identity: document0037(3), Phone: "+8613900000002", Card: "000012345680"}
	employNamedApplicant28(t, x, app)
}

// employNamedApplicant28 按指定的独立申请号建档，避免与多张在办原单共用身份。
func employNamedApplicant28(t *testing.T, x *formal0037, app formalApplicant0037) {
	t.Helper()
	x.prepareApplicant0037(t, app)
	d := x.register0037(t)
	v := x.fill0037(t, d)
	decideRevision28(t, x, d.RevisionID)
	verifyPhotoFields28(t, v)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, v.checker, sent)
	ap := approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	x.arrive0037(t, v, ap)
}

// decideRevision28 由被派到的 HR 从 HTTP 打开本修订全部待核任务，看原件后逐人异人。
func decideRevision28(t *testing.T, x *formal0037, revision int64) {
	t.Helper()
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	count := 0
	for _, item := range page.Items {
		if item.RevisionId != revision || item.State != "PENDING" {
			continue
		}
		task := nameTask28(t, x.checker, item.ReviewId)
		require.NotEmpty(t, task.Originals)
		decideName28(t, x.checker, task)
		count++
	}
	require.Positive(t, count, fmt.Sprint("修订", revision, "缺少待核同名任务"))
}

// TestPER0028EditedAfterSubmitHTTP 提交后本人证件由代录更正，旧结论作废并重派新组。
func TestPER0028EditedAfterSubmitHTTP(t *testing.T) {
	x, _ := startNameEnv28(t, func(items []object) []object { return proxyCatalog0036(nameCatalog28(items)) })
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "proxyFill")
	name := "改证同名核对员工"
	first := x.employ0037(t, formalApplicant0037{Name: name})
	x.proxy = service.ProxyReason{Kind: "OTHER", Detail: "本次委托经办人录入"}
	x.prepareApplicant0037(t, formalApplicant0037{Name: name})
	d := x.register0037(t)
	require.Equal(t, "PROXY", d.FillMode)
	v := proxyIntake28(t, x, d)
	x.submitProxy0036(t, v)
	old := pendingNameReview28(t, x, d)
	require.Equal(t, first.PersonID, *old.CandidateID)
	decideRevision28(t, x, d.RevisionID)
	// 提交后更正证件号码，已完成的异人结论不能再沿用。
	v.proxySave0036(t, v.proxyMaterial0036(t, "EDIT", "PROXY_SAVE"), map[string]string{"identity.kind": "CN_ID", "identity.number": document0037(9)})
	require.Equal(t, "INVALID", x.db.Client.HcmPerReview.GetX(x.ctx, old.ID).State)
	require.Equal(t, "VERIFY", x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID).Stage)
	v.proxySave0036(t, v.proxyMaterial0036(t, "EDIT", "PROXY_SUBMIT"), nil)
	finishReissued28(t, x, v, d)
}

// finishReissued28 更正与归并后都应只有新代待办，再由核对人交结论、经办人送审。
func finishReissued28(t *testing.T, x *formal0037, v *intake0035, d *ent.HcmPerDocket) {
	t.Helper()
	doc := x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	rows := activeNameRows28(t, x, d.RevisionID)
	require.Len(t, rows, 1)
	requireReissuedRow28(t, x, d, rows[0])
	decideRevision28(t, x, d.RevisionID)
	sent := verifyEntrySubmit28(t, v, doc)
	require.Equal(t, "PENDING", sent["state"])
}

// proxyIntake28 按正式代录夹具建立本单的受控材料会话。
func proxyIntake28(t *testing.T, x *formal0037, d *ent.HcmPerDocket) *intake0035 {
	t.Helper()
	o := &originals21{approvalEnv: x.approvalEnv, store: x.store, d: d}
	o.store.Uses = data.UseGuard{Clock: o, Scopes: o.scopes}
	v := &intake0035{originals21: o, ctx: x.ctx}
	v.store.Session = proxyActor0036(t, v.reader)
	v.platform.Materials = func(int64) data.SecretRepo { return v.store }
	return v
}

// TestPER0028MergedCandidateHTTP 候选档案合并后旧同名结论作废，整组重新派发后再送审。
func TestPER0028MergedCandidateHTTP(t *testing.T) {
	x, _ := startNameEnv28(t, func(items []object) []object { return pairCatalog29(nameCatalog28(items)) })
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	name := a.DisplayName
	app := formalApplicant0037{Name: name, Subject: "verified-joiner-3", Login: "joiner3", Identity: document0037(3), Phone: "+8613900000002", Card: "000012345680"}
	x.prepareApplicant0037(t, app)
	d := x.register0037(t)
	v := x.fill0037(t, d)
	old := pendingNameReview28(t, x, d)
	require.Equal(t, a.ID, *old.CandidateID)
	decideRevision28(t, x, d.RevisionID)
	// 候选档案正式合并后，旧异人结论和原任务不能沿用。
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成归属核对", "requestId": rand.Text()}
	merged := pairApply29(t, x, q)
	require.Equal(t, "APPLIED", merged["execution"])
	require.Equal(t, "INVALID", x.db.Client.HcmPerReview.GetX(x.ctx, old.ID).State)
	require.NotNil(t, x.db.Client.HcmPerReview.GetX(x.ctx, old.ID).Verdict)
	finishReissued28(t, x, v, d)
}

// TestPER0028ApprovedNewPersonHTTP 审批通过后新增同名员工只补核，核对完回原步骤且不重新审批。
func TestPER0028ApprovedNewPersonHTTP(t *testing.T) {
	x, _ := startNameEnv28(t, nameCatalog28)
	name := "批后新增同名员工"
	x.prepareApplicant0037(t, formalApplicant0037{Name: name})
	d := x.register0037(t)
	v, ap := x.approve0037(t, d)
	require.Equal(t, "APPROVED", x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID).ApprovalState)
	// 另一份新单办理入职后出现同名员工，已批原单只补做同名核对。
	second := formalApplicant0037{Name: name, Subject: "verified-joiner-2", Login: "joiner2", Identity: document0037(2), Phone: "+8613900000001", Card: "000012345679"}
	x.employ0037(t, second)
	doc := x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	require.Equal(t, "APPROVED", x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID).ApprovalState)
	require.Equal(t, "ARRIVAL", doc.Stage)
	rows := activeNameRows28(t, x, d.RevisionID)
	require.Len(t, rows, 1)
	requireReissuedRow28(t, x, d, rows[0])
	// 补核完成异人后直接回到原到岗步骤，不再产生第二次审批。
	decideRevision28(t, x, d.RevisionID)
	x.arrive0037(t, v, ap)
	require.Equal(t, "APPROVED", x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID).ApprovalState)
	approved := x.db.Client.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_APPROVE"), hcmcommand.ObjectKey(fmt.Sprintf("case:%d", d.CaseID)))
	require.Equal(t, 1, approved.CountX(x.ctx))
}

// TestPER0028BlockedRetryHTTP 无合格核对人时明确受阻，补上合格人后正式重派并完成送审。
func TestPER0028BlockedRetryHTTP(t *testing.T) {
	x, _ := startNameEnv28(t, func(items []object) []object { return proxyCatalog0036(nameCatalog28(items)) })
	revokeCheckName28(t, x)
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "proxyFill")
	name := "受阻同名员工"
	first := x.employ0037(t, formalApplicant0037{Name: name})
	x.proxy = service.ProxyReason{Kind: "OTHER", Detail: "本次委托经办人录入"}
	x.prepareApplicant0037(t, formalApplicant0037{Name: name})
	d := x.register0037(t)
	v := proxyIntake28(t, x, d)
	x.submitProxy0036(t, v)
	// 无合格核对人只能冻结候选，不得预派任何待办。
	old := onlyNameReview28(t, x, d)
	require.Equal(t, "BLOCKED", old.State)
	require.Equal(t, first.PersonID, *old.CandidateID)
	require.Zero(t, x.db.Client.HcmPerTaskPool.Query().Where(hcmpertaskpool.ReviewID(old.ID)).CountX(x.ctx))
	resumeBlocked28(t, x, v, old)
}

// resumeBlocked28 核实重派后新代只有一个可用来源，并走完核对和送审。
func resumeBlocked28(t *testing.T, x *formal0037, v *intake0035, old *ent.HcmPerReview) {
	t.Helper()
	d := v.d
	// 补上合格核对人后由现任经办正式重派，受阻组按新代重建。
	perDirect(t, x.fixture, x.account, "checkName")
	v.d = x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	v.readDraft0037(t)
	approvalConfirm(t, v.reader, approvalAction(v.draft, "REDISPATCH"))
	require.Equal(t, "INVALID", x.db.Client.HcmPerReview.GetX(x.ctx, old.ID).State)
	doc := x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	rows := activeNameRows28(t, x, d.RevisionID)
	require.Len(t, rows, 1)
	requireReissuedRow28(t, x, d, rows[0])
	require.Equal(t, 1, x.db.Client.HcmPerTaskPool.Query().Where(hcmpertaskpool.ReviewID(rows[0].ID), hcmpertaskpool.ClosedAtIsNil()).CountX(x.ctx))
	decideRevision28(t, x, d.RevisionID)
	sent := verifyEntrySubmit28(t, v, doc)
	require.Equal(t, "PENDING", sent["state"])
}

// startNameEnv28 启动正式环境并安装同名派发、材料端口和 HTTP 处理入口。
func startNameEnv28(t *testing.T, extend func([]object) []object) (*formal0037, nethttp.Handler) {
	t.Helper()
	x := startNameFormalWith0037(t, extend)
	x.store.Reviewers = directory.DispatchNameReviewers
	return x, nameHTTP28(x)
}

// nameHTTP28 挂载真实 HTTP 处理入口供经办和核对人调用。
func nameHTTP28(x *formal0037) nethttp.Handler {
	handler := adminserver.NewPersonnelHTTP(x.platform, x.db.Client, x.keys)
	x.platform.Materials = func(int64) data.SecretRepo { return x.store }
	x.http, x.reader.http, x.checker.http = handler, handler, handler
	return handler
}

// pendingNameReview28 回读当前修订唯一待核同名行并断言仍待处理。
func pendingNameReview28(t *testing.T, x *formal0037, d *ent.HcmPerDocket) *ent.HcmPerReview {
	t.Helper()
	row := onlyNameReview28(t, x, d)
	require.Equal(t, "PENDING", row.State)
	return row
}

// onlyNameReview28 取首派唯一同名行，是否有合格核对人决定其状态。
func onlyNameReview28(t *testing.T, x *formal0037, d *ent.HcmPerDocket) *ent.HcmPerReview {
	t.Helper()
	return x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(d.RevisionID), hcmperreview.Kind("NAME")).OnlyX(x.ctx)
}

// activeNameRows28 读取当前修订未失效的同名行。
func activeNameRows28(t *testing.T, x *formal0037, revision int64) []*ent.HcmPerReview {
	t.Helper()
	return x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(revision), hcmperreview.Kind("NAME"),
		hcmperreview.StateNEQ("INVALID")).Order(hcmperreview.ByID()).AllX(x.ctx)
}

// nameRows28 读取当前修订全部历史同名行。
func nameRows28(t *testing.T, x *formal0037, d *ent.HcmPerDocket) []*ent.HcmPerReview {
	t.Helper()
	return x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(d.RevisionID), hcmperreview.Kind("NAME")).
		Order(hcmperreview.ByID()).AllX(x.ctx)
}

// requireReissuedRow28 新行必须待核且代次与当前原单一致。
func requireReissuedRow28(t *testing.T, x *formal0037, d *ent.HcmPerDocket, row *ent.HcmPerReview) {
	t.Helper()
	doc := x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID)
	require.Equal(t, "PENDING", row.State)
	require.Equal(t, doc.MatchEpoch, *row.MatchEpoch)
	require.Equal(t, doc.MatchEpoch, int64(row.Generation))
}

// verifyEntrySubmit28 刷新原单和草稿后逐项核验并由经办送审。
func verifyEntrySubmit28(t *testing.T, v *intake0035, doc *ent.HcmPerDocket) object {
	t.Helper()
	v.d = doc
	v.readDraft0037(t)
	verifyPhotoFields28(t, v)
	return approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
}

// verifyPhotoFields28 按正式七项核验入口逐项确认。
func verifyPhotoFields28(t *testing.T, v *intake0035) {
	t.Helper()
	for _, field := range []per.PhotoField{per.IDType, per.IDName, per.IDNumber, per.IDExpiry, per.CardNumber, per.CardBank, per.CardHolder} {
		v.verifyField0037(t, field)
	}
}

// revokeCheckName28 通过正式直授撤销当前唯一核对人的同名核对权。
func revokeCheckName28(t *testing.T, x *formal0037) {
	t.Helper()
	g := x.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.checkName")).OnlyX(x.ctx)
	rev := directRequest(t, x.fixture, g.UserID, "REVOKE")
	rev["recordId"], rev["recordVersion"] = g.ID, g.Version
	directCommit(t, x.fixture, rev)
}

// requireEmployeeNoNameHint28 员工端只看到本人资料提交状态，不泄露同名候选或核对任务。
func requireEmployeeNoNameHint28(t *testing.T, x *formal0037, d *ent.HcmPerDocket, handler nethttp.Handler) {
	t.Helper()
	access := x.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(d.CaseID), hcmperentryaccess.BindingIDNotNil()).
		Order(ent.Desc(hcmperentryaccess.FieldID)).FirstX(x.ctx)
	user := x.db.Client.User.GetX(x.ctx, uint32(access.UserID))
	login := object{"username": user.Username, "password": x.logins[d.SubjectKey], "grant_type": "password"}
	emp := perLoginHTTP(t, x.checker, login)
	emp.http = handler
	// 员工端只读本人提交状态和列表，不能出现候选或核对任务字样。
	status := emp.call(t, "enterprise-personnel-entry/status", object{"caseId": fmt.Sprint(d.CaseID)}, 200)
	require.Equal(t, object{"caseId": fmt.Sprint(d.CaseID), "accessState": status["accessState"]}, status)
	list := emp.call(t, "enterprise-personnel-entry/list", object{"page": 1, "pageSize": 20}, 200)
	raw, err := json.Marshal(list)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "同名")
	require.NotContains(t, string(raw), "candidate")
	require.NotContains(t, string(raw), "review")
}
