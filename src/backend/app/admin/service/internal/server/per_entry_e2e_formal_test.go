// 端到端正式流程从 HTTP 走完整条链，任何一步都不手插数据；未接正式入口的步骤明确失败并注明等待分支。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/server"
	"strconv"
	"strings"
	"testing"
)

// e2ePassword 本人激活时提交的合成口令。
const e2ePassword = "Jx7!mQ2#pL9a"

// e2eMode 本次发单的填写方式和代录原因。
type e2eMode struct {
	mode        string // SELF 本人填写或 PROXY 代录
	proxyKind   string // 代录原因类别
	proxyDetail string // 其他原因说明
}

// e2eCase 一次端到端发起后的原单与本人登录信息。
type e2eCase struct {
	x        *formal0037         // 已配置的隔离企业和办理人
	caseID   string              // 原单号
	revision string              // 当前修订号
	docket   string              // 办理稿号
	login    string              // 本人登录名
	userID   uint32              // 待激活账号
	token    string              // 本人专用会话
	day      string              // 本次约定到岗日
	photos   map[string]e2ePhoto // 本人两次归单的原件回执与合成字节
	approved object              // 终审通过回执
}

// TestPEREntryE2EPrefixHTTP 已有入口的发起、用户管理核实发行和本人激活登录全程走 HTTP。
func TestPEREntryE2EPrefixHTTP(t *testing.T) {
	t.Run("self", func(t *testing.T) {
		e := startE2EFormal(t, e2eMode{mode: "SELF"})
		if e.docket == "" || e.token == "" {
			t.Fatal("本人办理的发起或激活未完成")
		}
	})
	t.Run("proxy", func(t *testing.T) {
		e := startE2EFormal(t, e2eMode{mode: "PROXY", proxyKind: "OTHER", proxyDetail: "本人不便操作"})
		if e.docket == "" || e.token == "" {
			t.Fatal("代录办理的发起或激活未完成")
		}
	})
}

// TestPEREntryE2EFormalSelf 本人填写到正式入职的端到端用例，缺入口时明确失败。
func TestPEREntryE2EFormalSelf(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	e2eFillSelf(t, &e)
	e2eContinueToEmployment(t, &e)
}

// TestPEREntryE2EFormalProxy 代录后本人确认的端到端用例，缺入口时明确失败。
func TestPEREntryE2EFormalProxy(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "PROXY", proxyKind: "OTHER", proxyDetail: "本人不便操作"})
	e2eProxyFill(t, &e)
	e2eConfirmProxy(t, &e)
	e2eContinueToEmployment(t, &e)
}

// TestPEREntryE2EReschedule 到岗前改期一次再入职的端到端用例，缺入口时明确失败。
func TestPEREntryE2EReschedule(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	e2eFillSelf(t, &e)
	e2eVerifyOriginals(t, &e)
	e2eNameReview(t, &e)
	e2eSubmitAndApprove(t, &e)
	// 改期须在到岗前完成，再按新日期报到查验并正式入职。
	e2eReschedule(t, &e)
	e2eReportAndInspect(t, &e)
	e2eDispatch(t, &e)
}

// e2eContinueToEmployment 统一接上核验、同名、审批、报到查验和正式入职步骤。
func e2eContinueToEmployment(t *testing.T, e *e2eCase) {
	t.Helper()
	e2eVerifyOriginals(t, e)
	e2eNameReview(t, e)
	e2eSubmitAndApprove(t, e)
	e2eReportAndInspect(t, e)
	e2eDispatch(t, e)
}

// e2ePhoto 只用本人归单回执定位 HR 要核看的原件。
type e2ePhoto struct {
	id      string // 归单原件号
	edition string // 本次原件版本
	body    []byte // 预期展示的实际上传内容
}

// TestPEREntryE2ESelfHTTP 独立验收本人从正式发起到声明后进入核验。
func TestPEREntryE2ESelfHTTP(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	e2eFillSelf(t, &e)
}

// e2eFillSelf 本人读取并暂存本次登记的资料，分别上传证件与银行卡后声明。
func e2eFillSelf(t *testing.T, e *e2eCase) {
	t.Helper()
	f := e2eGuest(e.x.fixture)
	f.token = e.token
	view := e.selfView(t, f)
	selfAssertFirstView0035(t, view)
	q := e2eTarget(view)
	values := e.x.person.details0037()
	q["values"], q["mask"] = values, slices.Sorted(maps.Keys(values))
	saved := f.call(t, "my-entry/save", q, 200)
	require.Equal(t, e.caseID, saved["caseId"])
	require.Equal(t, "FILL", saved["stage"])
	// 两份原件分别按最新页面上传，保留各自回执供经办人核看。
	e.photos = make(map[string]e2ePhoto)
	for _, kind := range []string{"ID_BOTH", "BANK_CARD"} {
		e.photos[kind] = e.uploadSelf(t, f, kind)
	}
	e.declareSelf(t, f)
}

// selfView 只从本人页面取最新版本，单据号与修订都须符合发单回执。
func (e *e2eCase) selfView(t *testing.T, f *fixture) object {
	t.Helper()
	view := f.call(t, selfRead0037Path, object{"caseId": e.caseID}, 200)
	require.Equal(t, e.caseID, view["caseId"])
	require.Equal(t, e.revision, view["revision"])
	return view
}

// e2eTarget 新请求只沿用本人页面定位，不从持久层补入版本。
func e2eTarget(view object) object {
	return object{"caseId": view["caseId"], "revision": view["revision"], "version": view["version"], "epoch": view["epoch"], "requestId": rand.Text()}
}

// uploadSelf 本人首次上传，声明、分块和归单沿用同一请求号与页面版本。
func (e *e2eCase) uploadSelf(t *testing.T, f *fixture, kind string) e2ePhoto {
	t.Helper()
	raw := draftImage(t)
	q := e2eTarget(e.selfView(t, f))
	q["category"], q["sequence"], q["edition"], q["extension"] = kind, 1, "1", "png"
	q["size"], q["digest"] = strconv.Itoa(len(raw)), fmt.Sprintf("%x", sha256.Sum256(raw))
	begin := f.call(t, "my-entry/photo", selfPhase0037(q, "BEGIN"), 200)
	require.NotEmpty(t, begin["uploadId"])
	selfPhotoParts0037(t, f, q, raw)
	done := f.call(t, "my-entry/photo", selfPhase0037(q, "ATTACH"), 200)
	require.NotEmpty(t, done["assetId"])
	require.NotEqual(t, "0", done["assetId"])
	require.Equal(t, "1", done["assetEdition"])
	return e2ePhoto{id: done["assetId"].(string), edition: done["assetEdition"].(string), body: raw}
}

// declareSelf 本人签署真实性声明，回读同一原单核对步骤和版本。
func (e *e2eCase) declareSelf(t *testing.T, f *fixture) {
	t.Helper()
	q := e2eTarget(e.selfView(t, f))
	q["truth"] = true
	got := f.call(t, "my-entry/declare", q, 200)
	require.Equal(t, "VERIFY", got["stage"])
	view := e.selfView(t, f)
	require.Equal(t, "VERIFY", view["stage"])
	require.Equal(t, got["version"], view["version"])
}

// e2eProxyFill 经办代录等待 b36e 的正式代录入口。
func e2eProxyFill(t *testing.T, _ *e2eCase) {
	t.Helper()
	pendingE2E(t, "HR 代录", "b36e", "/admin/v1/enterprise-personnel-verify/proxy/save")
}

// e2eConfirmProxy 代录后的本人确认等待 b35e 的本人专用入口。
func e2eConfirmProxy(t *testing.T, _ *e2eCase) {
	t.Helper()
	pendingE2E(t, "代录后本人确认", "b35e", "/admin/v1/my-entry/answer")
}

// e2eVerifyOriginals HR 看原件逐项核验等待 b36v 的核验入口。
func e2eVerifyOriginals(t *testing.T, _ *e2eCase) {
	t.Helper()
	pendingE2E(t, "HR 看原件逐项核验", "b36v", "/admin/v1/enterprise-personnel-verify/item/verify")
}

// e2eNameReview 同名时另一位 HR 核对等待 b45n-finish 的同名任务入口。
func e2eNameReview(t *testing.T, _ *e2eCase) {
	t.Helper()
	pendingE2E(t, "系统查出同名时另一位 HR 核对", "b45n-finish", "/admin/v1/enterprise-personnel/names/tasks|task|original|decide")
}

// e2eSubmitAndApprove 送审与两级审批的审批原件核看等待 b36v 的正式入口。
func e2eSubmitAndApprove(t *testing.T, _ *e2eCase) {
	t.Helper()
	pendingE2E(t, "送审与两级审批（审批人先看原件）", "b36v；前置还等 b35e、b45n-finish",
		"/admin/v1/enterprise-personnel/approvals/preview|change 与 /admin/v1/enterprise-personnel-verify/original/view|shown")
}

// e2eReschedule 到岗前改期一次等待 b41 的改期正式入口。
func e2eReschedule(t *testing.T, _ *e2eCase) {
	t.Helper()
	pendingE2E(t, "到岗前改期一次", "b41", "/admin/v1/enterprise-personnel-reschedule/preview|submit")
}

// e2eReportAndInspect 报到和亲验均经 b42 的正式 HTTP 入口，先报到后亲验。
func e2eReportAndInspect(t *testing.T, e *e2eCase) {
	t.Helper()
	e2eAllowExecute(t, e)
	report := e2eReportArrival(t, e, e2eDocketVersion(t, e))
	inspect := object{"caseId": e.caseID, "arrivalId": report["arrivalId"], "expectedVersion": e2eDocketVersion(t, e),
		"personSeen": true, "originalSeen": true, "match": true, "requestId": rand.Text()}
	if got := e.x.reader.call(t, arrivalPath42+"inspect", inspect, 200); got["state"] != "INSPECTED" {
		t.Fatalf("亲验未受理：%v", got)
	}
}

// e2eReportArrival 登记真实到店并核对返回的实到状态与业务日。
func e2eReportArrival(t *testing.T, e *e2eCase, version string) object {
	t.Helper()
	q := object{"caseId": e.caseID, "expectedVersion": version, "actualDay": e.day,
		"sourceRef": "31", "requestId": rand.Text()}
	got := e.x.reader.call(t, arrivalPath42+"report", q, 200)
	if got["state"] != "REPORTED" || got["actualDay"] != e.day {
		t.Fatalf("报到未受理：%v", got)
	}
	return got
}

// e2eDispatch 到岗查验后由查验人经执行入口完成正式入职。
func e2eDispatch(t *testing.T, e *e2eCase) {
	t.Helper()
	if e.approved == nil {
		pendingE2E(t, "送审与审批（正式入职前）", "b36v、b45n-finish", "/admin/v1/enterprise-personnel/approvals/preview|change")
	}
	got := approvalConfirm(t, e.x.reader, entryAction(e.approved, "DISPATCH"))
	if got["execution"] != "APPLIED" {
		t.Fatalf("正式入职未生效：%v", got)
	}
}

// e2eAllowExecute 只补齐测试环境中查验人本店到岗资格，不改业务单据。
func e2eAllowExecute(t *testing.T, e *e2eCase) {
	t.Helper()
	perDirect(t, e.x.fixture, float64(e.x.maker.User.UserID), "execute")
}

// e2eDocketVersion 读取当前办理稿版本供页面 expectedVersion，不写入业务数据。
func e2eDocketVersion(t *testing.T, e *e2eCase) string {
	t.Helper()
	id, err := strconv.ParseInt(e.docket, 10, 64)
	if err != nil {
		t.Fatalf("办理稿号不合法：%v", err)
	}
	return strconv.FormatInt(e.x.db.Client.HcmPerDocket.GetX(e.x.ctx, id).Version, 10)
}

// startE2EFormal 走完 HR 发起、用户管理当面核实发行和本人激活登录，不预置登记或入口行。
func startE2EFormal(t *testing.T, mode e2eMode) e2eCase {
	t.Helper()
	x := startFormal0037(t)
	x.manager0037(t)
	// 为同一组已登录账号装配正式材料仓储和上传互斥。
	x.platform.Materials = nil
	x.http = server.NewPersonnelHTTP(x.platform, x.db.Client, x.keys)
	x.reader.http, x.checker.http = x.http, x.http
	x.person.Name = "端到端新人"
	e := e2eIssue(t, x, mode)
	e.x, e.userID = x, e2ePendingUser(t, x, e.login)
	e2eActivate(t, x, &e)
	return e
}

// e2eIssue 由 HR 经正式发单入口建立原单、待激活账号和办理稿。
func e2eIssue(t *testing.T, x *formal0037, mode e2eMode) e2eCase {
	t.Helper()
	login := "e2e-" + strings.ToLower(rand.Text())
	q := issueBody23("reg-"+rand.Text(), login, x.person.Name, x.day)
	q["terms"].(object)["supervisor"] = x.supervisor
	// 代录发起只追加原因和方式，不携带其他身份字段。
	if mode.mode == "PROXY" {
		q["mode"], q["proxyKind"], q["proxyDetail"] = "PROXY", mode.proxyKind, mode.proxyDetail
	}
	got := x.reader.call(t, issuePath, q, 200)
	if got["state"] != "FILL" || got["login"] != login {
		t.Fatalf("HR 发起未进入待填写：%v", got)
	}
	return e2eCase{caseID: got["caseId"].(string), revision: got["revisionId"].(string), docket: got["docketId"].(string), login: login, day: x.day}
}

// e2ePendingUser 由用户管理在真实用户列表中按登录名找到待激活账号。
func e2ePendingUser(t *testing.T, x *formal0037, login string) uint32 {
	t.Helper()
	list := x.call(t, "users?all=true", nil, 200)
	items, _ := list["items"].([]any)
	for _, item := range items {
		row, _ := item.(object)
		if row["username"] == login {
			return uint32(row["id"].(float64))
		}
	}
	t.Fatalf("用户管理列表找不到待激活账号 %s", login)
	return 0
}

// e2eActivate 用户管理发行一次性凭据，本人设密登录并回读自己的单据入口。
func e2eActivate(t *testing.T, x *formal0037, e *e2eCase) {
	t.Helper()
	issued := e2eIssueActivation(t, x.fixture, e.userID)
	e2eConsumeActivation(t, x.fixture, issued)
	e.token = e2eLogin(t, x.fixture, e.login, e2ePassword)
	e2eCheckEntry(t, x.fixture, e)
}

// e2eIssueActivation 用户管理当面核实后经正式入口发行激活凭据。
func e2eIssueActivation(t *testing.T, f *fixture, user uint32) object {
	t.Helper()
	out := f.call(t, activationIssuePath, object{"userId": user, "requestId": rand.Text()}, 200)
	if out["token"] == "" || out["issueNo"] == "" {
		t.Fatalf("激活凭据未返回：%v", out)
	}
	return out
}

// e2eConsumeActivation 本人不携带账号，只提交票号和口令密文完成设密。
func e2eConsumeActivation(t *testing.T, f *fixture, issued object) {
	t.Helper()
	q := object{"issueNo": issued["issueNo"], "token": issued["token"], "password": encoded24(t, f, e2ePassword), "requestId": rand.Text()}
	guest := e2eGuest(f)
	if guest.call(t, activationConsumePath, q, 200)["used"] != true {
		t.Fatal("激活设密未完成")
	}
}

// e2eLogin 本人使用新口令经平台登录入口取得专用会话。
func e2eLogin(t *testing.T, f *fixture, login, password string) string {
	t.Helper()
	q := object{"username": login, "password": encoded24(t, f, password), "grant_type": "password"}
	token, _ := e2eGuest(f).call(t, "login", q, 200)["access_token"].(string)
	if token == "" {
		t.Fatal("本人登录未取得会话")
	}
	return token
}

// e2eCheckEntry 本人专用会话只能看到自己的原单且入口处于可填写状态。
func e2eCheckEntry(t *testing.T, f *fixture, e *e2eCase) {
	t.Helper()
	joiner := e2eGuest(f)
	joiner.token = e.token
	list := joiner.call(t, "enterprise-personnel-entry/list", object{"page": 1, "pageSize": 20}, 200)
	if list["total"] != "1" {
		t.Fatalf("本人入口数量不符：%v", list)
	}
	status := joiner.call(t, "enterprise-personnel-entry/status", object{"caseId": e.caseID}, 200)
	if status["accessState"] != "WRITABLE" {
		t.Fatalf("本人入口状态不符：%v", status)
	}
}

// e2eGuest 返回不带登录会话的同一测试环境，用于本人和公开入口。
func e2eGuest(f *fixture) *fixture {
	guest := *f
	guest.token = ""
	return &guest
}

// pendingE2E 明确报告缺少正式入口的步骤和等待合入的分支，不用跳过掩盖。
func pendingE2E(t *testing.T, step, branch, entry string) {
	t.Helper()
	t.Fatalf("端到端缺少正式入口：%s，等待 %s 合入（%s）", step, branch, entry)
}
