// 端到端正式流程从 HTTP 走完整条链，任何一步都不手插数据；未接正式入口的步骤明确失败并注明等待分支。
package server_test

import (
	"crypto/rand"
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
	x        *formal0037 // 已配置的隔离企业和办理人
	caseID   string      // 原单号
	revision string      // 当前修订号
	docket   string      // 办理稿号
	login    string      // 本人登录名
	userID   uint32      // 待激活账号
	token    string      // 本人专用会话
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
	startE2EFormal(t, e2eMode{mode: "SELF"})
	// 本人填写、上传、签署由 b35e 提供正式入口。
	pendingE2E(t, "本人填写、上传、签署", "b35e", "/admin/v1/my-entry/read|save|photo|declare")
}

// TestPEREntryE2EFormalProxy 代录后本人确认的端到端用例，缺入口时明确失败。
func TestPEREntryE2EFormalProxy(t *testing.T) {
	startE2EFormal(t, e2eMode{mode: "PROXY", proxyKind: "OTHER", proxyDetail: "本人不便操作"})
	// 经办代录由 b36e 提供正式入口，本人确认再由 b35e 接续。
	pendingE2E(t, "HR 代录", "b36e", "/admin/v1/enterprise-personnel-verify/proxy/save")
}

// TestPEREntryE2EReschedule 到岗前改期一次再入职的端到端用例，缺入口时明确失败。
func TestPEREntryE2EReschedule(t *testing.T) {
	startE2EFormal(t, e2eMode{mode: "SELF"})
	// 改期由 b41 提供正式入口，前置的本人填写和核验分别等待 b35e、b36v。
	pendingE2E(t, "到岗前改期（当前先停在本人填写）", "b41；前置还等 b35e、b36v、b45n-finish、b42", "/admin/v1/enterprise-personnel-reschedule/preview|submit")
}

// startE2EFormal 走完 HR 发起、用户管理当面核实发行和本人激活登录，不预置登记或入口行。
func startE2EFormal(t *testing.T, mode e2eMode) e2eCase {
	t.Helper()
	x := startFormal0037(t)
	x.manager0037(t)
	e := e2eIssue(t, x, mode)
	e.x, e.userID = x, e2ePendingUser(t, x, e.login)
	e2eActivate(t, x, &e)
	return e
}

// e2eIssue 由 HR 经正式发单入口建立原单、待激活账号和办理稿。
func e2eIssue(t *testing.T, x *formal0037, mode e2eMode) e2eCase {
	t.Helper()
	login := "e2e-" + strings.ToLower(rand.Text())
	q := issueBody23("reg-"+rand.Text(), login, "端到端新人", x.day)
	q["terms"].(object)["supervisor"] = x.supervisor
	// 代录发起只追加原因和方式，不携带其他身份字段。
	if mode.mode == "PROXY" {
		q["mode"], q["proxyKind"], q["proxyDetail"] = "PROXY", mode.proxyKind, mode.proxyDetail
	}
	got := x.reader.call(t, issuePath, q, 200)
	if got["state"] != "FILL" || got["login"] != login {
		t.Fatalf("HR 发起未进入待填写：%v", got)
	}
	return e2eCase{caseID: got["caseId"].(string), revision: got["revisionId"].(string), docket: got["docketId"].(string), login: login}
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
