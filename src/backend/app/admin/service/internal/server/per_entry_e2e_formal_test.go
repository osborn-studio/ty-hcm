// 端到端正式流程从 HTTP 走完整条链，任何一步都不手插数据。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"maps"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/server"
)

// e2ePassword 本人激活时提交的合成口令。
const e2ePassword = "Jx7!mQ2#pL9a"

// e2eMode 本次发单的填写方式和代录原因。
type e2eMode struct {
	future      bool   // 初始入职日定在次日，供提前改期
	mode        string // SELF 本人填写或 PROXY 代录
	proxyKind   string // 代录原因类别
	proxyDetail string // 其他原因说明
}

// e2eCase 一次端到端发起后的原单与本人登录信息。
type e2eCase struct {
	namesake bool                // 已有另一名同名员工
	mode     string              // 发起时指定的填写方式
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
		e.checkBinding(t)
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

// checkBinding 手工核实凭据保留在原登记，账号绑定按编号可追溯同一主体。
func (e *e2eCase) checkBinding(t *testing.T) {
	t.Helper()
	db, ctx := e.x.db.Client, e.x.ctx
	reg := db.HcmPerRegistration.Query().Where(hcmperregistration.CaseID(int64Must23(t, e.caseID))).OnlyX(ctx)
	bind := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(e.userID)), hcmpersonbinding.EndedAtIsNil()).OnlyX(ctx)
	require.Equal(t, reg.SubjectKey, bind.PersonKey)
	require.NotNil(t, reg.VerifiedRef)
	require.Regexp(t, "^manual:[0-9a-f]{64}$", *reg.VerifiedRef)
	require.Equal(t, fmt.Sprintf("registration:%d", reg.ID), bind.EvidenceRef)
}

// TestPEREntryE2EFormalSelf 本人填写到正式入职的端到端用例。
func TestPEREntryE2EFormalSelf(t *testing.T) {
	first := startE2EFormal(t, e2eMode{mode: "SELF"})
	e2eFillSelf(t, &first)
	e2eContinueToEmployment(t, &first)
	// 另一个同名人也由同一经办从正式发单起办理，证件和联系方式完全独立。
	x := first.x
	x.person = (formalApplicant0037{Name: x.person.Name}).applicant0037(2)
	e := e2eStartApplicant(t, x, e2eMode{mode: "SELF"})
	e.namesake = true
	e2eFillSelf(t, &e)
	e2eContinueToEmployment(t, &e)
}

// TestPEREntryE2EFormalProxy 代录后本人确认的端到端用例。
func TestPEREntryE2EFormalProxy(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "PROXY", proxyKind: "OTHER", proxyDetail: "本人不便操作"})
	e2eProxyFill(t, &e)
	e2eConfirmProxy(t, &e)
	e2eContinueToEmployment(t, &e)
}

// TestPEREntryE2EReschedule 到岗前改期一次再入职的端到端用例。
func TestPEREntryE2EReschedule(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF", future: true})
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
	e.declareSelf(t, e.prepareSelf(t))
}

// prepareSelf 保留声明前的本人会话，便于核对识别完成与本人声明的先后顺序。
func (e *e2eCase) prepareSelf(t *testing.T) *fixture {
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
	return f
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

// e2eConfirmProxy 代录完成后本人按当前页面核对内容并确认。
func e2eConfirmProxy(t *testing.T, e *e2eCase) {
	t.Helper()
	f := e2eGuest(e.x.fixture)
	f.token = e.token
	view := e.selfView(t, f)
	selfProxyView0035(t, e.x, view)
	_, reply := confirmMyEntry(t, f, view)
	require.Equal(t, reply["version"], e.selfView(t, f)["version"])
}

// confirmMyEntry 仅携带本人回读的版本和本次确认动作，返回原请求供断网重试。
func confirmMyEntry(t *testing.T, f *fixture, view object) (object, object) {
	t.Helper()
	q := e2eTarget(view)
	q["action"] = "CONFIRM"
	reply := f.call(t, "my-entry/answer", q, 200)
	require.Equal(t, view["caseId"], reply["caseId"])
	require.Equal(t, "", reply["state"])
	return q, reply
}

// TestPEREntryE2EVerifyHTTP 从 HR 发起到经办人看原件、逐项核验和回读结论。
func TestPEREntryE2EVerifyHTTP(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	e2eFillSelf(t, &e)
	e2eVerifyOriginals(t, &e)
}

// e2eVerifyOriginals 从核验页面取项目代次，每次沿用上一次受理回执的页面版本。
func e2eVerifyOriginals(t *testing.T, e *e2eCase) {
	t.Helper()
	view := e.verification(t, "PENDING")
	if e.namesake {
		checkNamesakeReview(t, view)
	}
	// 每一项都使用上一项返回的最新版本。
	target := view["target"].(object)
	for _, row := range view["items"].([]any) {
		item := row.(object)
		key := item["item"].(string)
		q := itemRequest36(target, key, int32(item["generation"].(float64)))
		e.checkOriginal(t, key, q)
		got := e.x.reader.call(t, verifyPath+"item/verify", q, 200)
		target = got["target"].(object)
		require.Equal(t, e.caseID, target["caseId"])
		require.Equal(t, e.revision, target["revisionId"])
	}
	// 每一项均应由本次核验产生人工结论，且最后回读版本须与回执一致。
	require.Equal(t, target, e.verification(t, "PASSED")["target"])
}

// checkNamesakeReview 同名待核期间仍可核验原件，送审必须等待另一位经办核对。
func checkNamesakeReview(t *testing.T, view object) {
	t.Helper()
	require.Equal(t, "WAIT", view["duplicate"])
	require.Contains(t, view["duplicateActions"], "WAIT_HR")
	require.Contains(t, view["blockers"], "DUPLICATE")
	require.Contains(t, view["actions"], "VERIFY")
	require.NotContains(t, view["actions"], "SUBMIT")
}

// verification 单独列出本次本人填写应核的十项，缺项、重复或错误结论均失败。
func (e *e2eCase) verification(t *testing.T, state string) object {
	t.Helper()
	view := e.x.reader.call(t, verifyPath+"read", object{"caseId": e.caseID, "purpose": "VERIFY"}, 200)
	require.Equal(t, "VERIFY", view["stage"])
	require.Equal(t, e.mode, view["mode"])
	e.matchOriginals(t, view)
	// 受理时间和人工标记须来自核验后重新读取的页面。
	var seen []string
	for _, raw := range view["items"].([]any) {
		item := raw.(object)
		seen = append(seen, item["item"].(string))
		require.Equal(t, state, item["state"], item["item"])
		if state == "PASSED" {
			require.Equal(t, true, item["manual"])
			require.NotEmpty(t, item["decidedAt"])
		}
	}
	require.ElementsMatch(t, []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "identity.expiry",
		"bank.name", "bank.number", "bank.photo", "bank.holder"}, seen)
	return view
}

// matchOriginals 按人员和卡片两种不同类别核验当前原件的标识和版本。
func (e *e2eCase) matchOriginals(t *testing.T, view object) {
	t.Helper()
	// 经办人获准看到的两件原件须与该员工真实归单的两件完全相符。
	require.Len(t, view["originals"], 2)
	for _, kind := range []string{"ID_BOTH", "BANK_CARD"} {
		file := taskFile36(t, view, kind == "BANK_CARD")
		require.Equal(t, e.photos[kind].id, file["assetId"])
		require.Equal(t, e.photos[kind].edition, file["edition"])
	}
}

// checkOriginal 先校验下载内容与本人归单字节一致，再确认已展示并提交当前查阅键。
func (e *e2eCase) checkOriginal(t *testing.T, key string, q object) {
	t.Helper()
	if key == "phone" {
		q["explanation"] = "已电话核实本人"
		return
	}
	kind := "ID_BOTH"
	if strings.HasPrefix(key, "bank.") {
		kind = "BANK_CARD"
	}
	// 使用本人归单回执中的原件号和版本，不能借用其他单据。
	photo := e.photos[kind]
	o := &originals21{approvalEnv: e.x.approvalEnv, body: photo.body}
	arg := object{"caseId": e.caseID, "assetId": photo.id, "edition": photo.edition}
	read := o.view36(t, arg, 200)
	require.NotEmpty(t, read)
	o.shown36(t, arg, read, 200)
	q["readKey"] = read
	holderDefaults36(q, key)
}

// e2eReportAndInspect 报到和亲验均经 b42 的正式 HTTP 入口，先报到后亲验。
func e2eReportAndInspect(t *testing.T, e *e2eCase) {
	t.Helper()
	report := e2eReportArrival(t, e, e2eDocketVersion(t, e))
	e.x.reader.call(t, approvalPath+"preview", entryAction(e.approved, "DISPATCH"), 409)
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
	require.NotNil(t, e.approved)
	q := entryAction(e.approved, "DISPATCH")
	got := approvalConfirm(t, e.x.reader, q)
	require.Equal(t, "APPLIED", got["execution"])
	replay := e.x.reader.call(t, approvalPath+"change", q, 200)
	require.Equal(t, "APPLIED", replay["execution"])
	// 最终只读比对工作、首段、工号、占用和薪资，不从库中取得任何提交参数。
	e.x.day = e.day
	e.x.employed0040(t, int64Must23(t, e.docket))
}

// e2eDocketVersion 只用本次经办登录按原单回读的当前版本。
func e2eDocketVersion(t *testing.T, e *e2eCase) string {
	t.Helper()
	page := e.x.reader.call(t, arrivalPath42+"detail", object{"caseId": e.caseID}, 200)
	require.Equal(t, e.caseID, page["caseId"])
	require.Equal(t, "READY", page["executionState"])
	require.NotEmpty(t, page["version"], "到岗页缺少报到和亲验所需的原单办理版本")
	return page["version"].(string)
}

// startE2EFormal 环境只配置组织、账号和权限，审批与核验均由各自登录发起。
func startE2EFormal(t *testing.T, mode e2eMode) e2eCase {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: e2eCatalog})
	x.manager0037(t)
	perDirect(t, x.fixture, x.account, "checkName")
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "execute")
	e2eService(t, x)
	x.person.Name = "端到端新人"
	if mode.future {
		day, err := time.Parse(time.DateOnly, x.day)
		require.NoError(t, err)
		x.day = day.AddDate(0, 0, 1).Format(time.DateOnly)
	}
	return e2eStartApplicant(t, x, mode)
}

// e2eCatalog 启用同名核对与到岗改期的真实动作目录。
func e2eCatalog(items []object) []object {
	return dateCatalog41(nameCatalog28(items))
}

// e2eService 启动本机临时服务，共用正式装配、上传互斥与受控材料仓储。
func e2eService(t *testing.T, x *formal0037) {
	t.Helper()
	x.platform.Materials = nil
	host := httptest.NewServer(server.NewPersonnelHTTP(x.platform, x.db.Client, x.keys))
	t.Cleanup(host.Close)
	endpoint, err := url.Parse(host.URL)
	require.NoError(t, err)
	handler := httputil.NewSingleHostReverseProxy(endpoint)
	x.http, x.reader.http, x.checker.http = handler, handler, handler
}

// e2eStartApplicant 发单后从用户管理定位待激活账号，分离本人会话。
func e2eStartApplicant(t *testing.T, x *formal0037, mode e2eMode) e2eCase {
	t.Helper()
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
	return e2eCase{mode: mode.mode, caseID: got["caseId"].(string), revision: got["revisionId"].(string), docket: got["docketId"].(string), login: login, day: x.day}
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
