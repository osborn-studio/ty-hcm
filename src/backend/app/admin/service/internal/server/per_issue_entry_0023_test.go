// P78 首次发单只从已保存稿进入，开户失败不改变原稿，重传不会重复开户。
package server_test

import (
	"crypto/rand"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/directory"
)

const issuePath = "enterprise-personnel/drafts/issue"

// issueBody23 只提交已核登记、本人账号和本次发单选择。
func issueBody23(registration, login, name, day string) object {
	return object{"registration": registration, "login": login, "name": name, "mode": "SELF",
		"terms": object{"company": "co1", "store": "4001", "position": "post1", "start": day, "employment": "FULL_TIME",
			"noProbation": true, "payGroup": "pay2", "amount": "6300", "seat": "COUNT"}, "requestId": rand.Text(), "confirmed": true}
}

// TestPER0023FormalIssue 一张草稿只产生一个待激活账号、一份登记和一张办理稿。
func TestPER0023FormalIssue(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := seedRegistration23(t, x)
	beforePerson := x.db.Client.HcmPerPerson.Query().CountX(x.ctx)
	q := issueBody23(key, x.person.Login, x.person.Name, x.day)
	q["terms"].(object)["supervisor"] = x.supervisor
	got := x.reader.call(t, issuePath, q, 200)
	require.Equal(t, "FILL", got["state"])
	require.Equal(t, key, got["registration"])
	checkIssued23(t, x, got, beforePerson)
	// 同一请求号重传只回查原命令，不产生第二个账号或第二张办理稿。
	again := x.reader.call(t, issuePath, q, 200)
	require.Equal(t, got, again)
	require.Equal(t, 1, x.db.Client.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_ENTRY_ISSUE")).CountX(x.ctx))
	require.Equal(t, 1, x.db.Client.HcmPerEntryAccess.Query().CountX(x.ctx))
}

// seedRegistration23 预置已核登记；无真实核实入口时由同一规范摘要生成稳定引用。
func seedRegistration23(t *testing.T, x *formal0037) string {
	t.Helper()
	return seedRegistration23For(t, x, x.person.Login, x.person.Name)
}

// seedRegistration23For 按指定账号选择生成已核登记的规范摘要。
func seedRegistration23For(t *testing.T, x *formal0037, login, name string) string {
	t.Helper()
	key := "reg-" + rand.Text()
	d := directory.NewEntryRegistrationDigests(directory.EntryRegistrationDigestInput{
		Tenant: 1, Book: x.book.ID, Company: x.person.Company, Store: "4001", Key: key, Login: login, Name: name,
	})
	x.db.Client.HcmPerRegistration.Create().SetTenantID(1).SetIssueBookID(x.book.ID).
		SetIssuerMember(int64(x.maker.User.MembershipID)).SetCompanyKey(x.person.Company).SetRegKey(key).
		SetSubjectKey(x.person.Subject).SetState("VERIFIED").SetVerifiedRef("verified").
		SetBodyDigest(d.Body).SetScopeDigest(d.Scope).SaveX(x.ctx)
	return key
}

// checkIssued23 只允许待激活账号，不发密码、不建档、不提前进入审批。
func checkIssued23(t *testing.T, x *formal0037, got object, beforePerson int) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	u := db.User.Query().Where(user.Username(x.person.Login)).OnlyX(ctx)
	require.Equal(t, user.StatusPending, *u.Status)
	cred := db.UserCredential.Query().Where(usercredential.UserID(u.ID)).OnlyX(ctx)
	require.Equal(t, usercredential.StatusUnverified, *cred.Status)
	require.Empty(t, cred.Credential)
	row := db.HcmPerRegistration.Query().Where(hcmperregistration.RegKey(got["registration"].(string))).OnlyX(ctx)
	require.Equal(t, "VERIFIED", row.State)
	require.NotNil(t, row.CaseID)
	require.Equal(t, beforePerson, db.HcmPerPerson.Query().CountX(ctx))
}

// managerLogin23 取已建档上级的现有登录名，验证跨企业登录唯一。
func managerLogin23(t *testing.T, x *formal0037) string {
	t.Helper()
	return *x.db.Client.User.GetX(x.ctx, x.maker.User.UserID).Username
}

// TestPER0023TakenLogin 登录名冲突整笔回滚，换名后同一登记可再次发起。
func TestPER0023DirectTakenLogin(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	taken := managerLogin23(t, x)
	key := seedRegistration23For(t, x, taken, x.person.Name)
	bad := issueBody23(key, taken, x.person.Name, x.day)
	bad["terms"].(object)["supervisor"] = x.supervisor
	accessBefore, docketBefore := x.db.Client.HcmPerEntryAccess.Query().CountX(x.ctx), x.db.Client.HcmPerDocket.Query().CountX(x.ctx)
	got := x.reader.call(t, issuePath, bad, 409)
	require.Equal(t, "PER_LOGIN_CONFLICT", got["reason"])
	checkNoIssue23(t, x, key, issueCounts{accessBefore, docketBefore})
	// 同一登记不能换登录名；重新核实出新的账号选择后可完成首次发单。
	same := issueBody23(key, x.person.Login, x.person.Name, x.day)
	same["terms"].(object)["supervisor"] = x.supervisor
	x.reader.call(t, issuePath, same, 409)
	free := seedRegistration23For(t, x, x.person.Login, x.person.Name)
	good := issueBody23(free, x.person.Login, x.person.Name, x.day)
	good["terms"].(object)["supervisor"] = x.supervisor
	x.reader.call(t, issuePath, good, 200)
}

// TestPER0023OpeningFailure 账号输入失败不得留下命令、原单、办理稿或登录账号。
func TestPER0023OpeningFailure(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	badLogin := strings.Repeat("a", 129)
	key := seedRegistration23For(t, x, badLogin, x.person.Name)
	bad := issueBody23(key, badLogin, x.person.Name, x.day)
	bad["terms"].(object)["supervisor"] = x.supervisor
	accessBefore, docketBefore := x.db.Client.HcmPerEntryAccess.Query().CountX(x.ctx), x.db.Client.HcmPerDocket.Query().CountX(x.ctx)
	x.reader.call(t, issuePath, bad, 400)
	checkNoIssue23(t, x, key, issueCounts{accessBefore, docketBefore})
	// 失败后另一次已核账号选择可用新请求号完成首次发单。
	free := seedRegistration23For(t, x, x.person.Login, x.person.Name)
	good := issueBody23(free, x.person.Login, x.person.Name, x.day)
	good["terms"].(object)["supervisor"] = x.supervisor
	x.reader.call(t, issuePath, good, 200)
}

// checkNoIssue23 只允许已核登记保留，其余均未落库。
func checkNoIssue23(t *testing.T, x *formal0037, key string, before issueCounts) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	require.Zero(t, db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_ENTRY_ISSUE")).CountX(ctx))
	require.Equal(t, before.Access, db.HcmPerEntryAccess.Query().CountX(ctx))
	require.Equal(t, before.Docket, db.HcmPerDocket.Query().CountX(ctx))
	require.Equal(t, "VERIFIED", db.HcmPerRegistration.Query().Where(hcmperregistration.RegKey(key)).OnlyX(ctx).State)
	require.Zero(t, db.User.Query().Where(user.Username(strings.Repeat("a", 129))).CountX(ctx))
}

// TestPER0034FormalIssue 代录原因独立密封，最低金额和免试用走同一正式发单。
func TestPER0034FormalIssue(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := seedRegistration23(t, x)
	q := issueBody23(key, x.person.Login, x.person.Name, x.day)
	q["mode"], q["proxyKind"], q["proxyDetail"] = "PROXY", "OTHER", "本人不便操作"
	q["terms"].(object)["supervisor"] = x.supervisor
	q["terms"].(object)["amount"] = "0.01"
	got := x.reader.call(t, issuePath, q, 200)
	require.Equal(t, "FILL", got["state"])
	// 原因只在独立用途下密封一次，响应和事件不得回显。
	require.Equal(t, 1, x.db.Client.HcmPerSecret.Query().Where(hcmpersecret.Item("REASON")).CountX(x.ctx))
}

// issueCounts 失败前后可比较的在办和办理稿数量。
type issueCounts struct {
	Access int // 本人可填写权限行
	Docket int // 办理稿
}

// TestPER0034WrongSupervisor 指定非当日有效上级整笔拒绝，改回唯一上级后成功。
func TestPER0034WrongSupervisor(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := seedRegistration23(t, x)
	bad := issueBody23(key, x.person.Login, x.person.Name, x.day)
	bad["terms"].(object)["supervisor"] = "missing-supervisor"
	got := x.reader.call(t, issuePath, bad, 409)
	require.Equal(t, "PER_CONFLICT", got["reason"])
	good := issueBody23(key, x.person.Login, x.person.Name, x.day)
	good["terms"].(object)["supervisor"] = x.supervisor
	x.reader.call(t, issuePath, good, 200)
}

// TestPER0034ExemptLabor 劳务免占必须带原因并独立密封，不能只改页面座位字段。
func TestPER0034ExemptLabor(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := seedRegistration23(t, x)
	q := issueBody23(key, x.person.Login, x.person.Name, x.day)
	terms := q["terms"].(object)
	terms["employment"], terms["seat"], terms["exemptReason"] = "LABOR", "EXEMPT", "合成免占原因"
	terms["supervisor"] = x.supervisor
	got := x.reader.call(t, issuePath, q, 200)
	require.Equal(t, "FILL", got["state"])
	require.Equal(t, 1, x.db.Client.HcmPerSecret.Query().Where(hcmpersecret.Item("OFFER")).CountX(x.ctx))
}

// TestPER0034IssueGuard 正式入口拒绝未确认、异常请求号、未知模式、错公司、缺上级及无权经办。
func TestPER0034IssueGuard(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := seedRegistration23(t, x)
	dockets := x.db.Client.HcmPerDocket.Query().CountX(x.ctx)
	assertIssueGuards(t, x, key, dockets)
	// 失败不留下原单、账号或命令，合法请求仍可办理。
	x.reader.call(t, issuePath, issueBody34(x, key), 200)
}

// issueBody34 构造合法的首次发单请求，供异常变体逐项改写。
func issueBody34(x *formal0037, key string) object {
	q := issueBody23(key, x.person.Login, x.person.Name, x.day)
	q["terms"].(object)["supervisor"] = x.supervisor
	return q
}

// issueGuardCase 一次异常发单请求的改写和预期状态码。
type issueGuardCase struct {
	edit func(object) // 本次改写的字段
	want int          // 预期状态码
}

// issueGuardCases 未确认、异常请求号、未知模式、错公司及缺上级的异常组。
func issueGuardCases() []issueGuardCase {
	return []issueGuardCase{
		{func(q object) { q["confirmed"] = false }, 400},
		{func(q object) { q["requestId"] = "x " }, 400},
		{func(q object) { q["requestId"] = strings.Repeat("1", 129) }, 400},
		{func(q object) { q["mode"] = "UNKNOWN" }, 400},
		{func(q object) { q["terms"].(object)["company"] = "co2" }, 403},
		{func(q object) { delete(q["terms"].(object), "supervisor") }, 409},
	}
}

// assertIssueGuards 逐项核验非法请求均被拒绝且不留下单据或命令。
func assertIssueGuards(t *testing.T, x *formal0037, key string, dockets int) {
	t.Helper()
	// 逐项发送异常请求，全部不得落库。
	for _, tc := range issueGuardCases() {
		q := issueBody34(x, key)
		tc.edit(q)
		got := x.reader.call(t, issuePath, q, tc.want)
		if tc.want == 403 {
			require.Equal(t, "PER_FORBIDDEN", got["reason"])
		}
	}
	// 有权公司的安排引用另一公司的登记，核权后仍因登记归属冲突而拒绝。
	other := *x
	other.person = (formalApplicant0037{Company: "co2"}).applicant0037(2)
	wrong := issueBody34(&other, seedRegistration23(t, &other))
	require.Equal(t, "PER_CONFLICT", x.reader.call(t, issuePath, wrong, 409)["reason"])
	// 越权账号不能借用他人入口发单。
	x.checker.call(t, issuePath, issueBody34(x, key), 403)
	// 任一拒绝后都不得留下原单或命令。
	require.Equal(t, dockets, x.db.Client.HcmPerDocket.Query().CountX(x.ctx))
	require.Zero(t, x.db.Client.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_ENTRY_ISSUE")).CountX(x.ctx))
}
