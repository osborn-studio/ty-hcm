// P78 首次发单只从已保存稿进入，开户失败不改变原稿，重传不会重复开户。
package server_test

import (
	"crypto/rand"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/service"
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

// seedRegistration23 预置已核登记；真实核实记录由 0033 流程产生，测试只提供稳定引用。
func seedRegistration23(t *testing.T, x *formal0037) string {
	t.Helper()
	key := "reg-" + rand.Text()
	x.db.Client.HcmPerRegistration.Create().SetTenantID(1).SetIssueBookID(x.book.ID).SetIssuerMember(int64(x.maker.User.MembershipID)).
		SetCompanyKey("co1").SetRegKey(key).SetSubjectKey(x.person.Subject).SetState("VERIFIED").SetVerifiedRef("verified").
		SetBodyDigest(strings.Repeat("a", 64)).SetScopeDigest(strings.Repeat("b", 64)).SaveX(x.ctx)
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
	key := seedRegistration23(t, x)
	bad := issueBody23(key, managerLogin23(t, x), x.person.Name, x.day)
	bad["terms"].(object)["supervisor"] = x.supervisor
	accessBefore, docketBefore := x.db.Client.HcmPerEntryAccess.Query().CountX(x.ctx), x.db.Client.HcmPerDocket.Query().CountX(x.ctx)
	got := x.reader.call(t, issuePath, bad, 409)
	require.Equal(t, "PER_LOGIN_CONFLICT", got["reason"])
	checkNoIssue23(t, x, key, issueCounts{accessBefore, docketBefore})
	// 新请求号与未被占用的登录名可完成首次发单。
	good := issueBody23(key, x.person.Login, x.person.Name, x.day)
	good["terms"].(object)["supervisor"] = x.supervisor
	x.reader.call(t, issuePath, good, 200)
}

// TestPER0023OpeningFailure 账号输入失败不得留下命令、原单、办理稿或登录账号。
func TestPER0023OpeningFailure(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := seedRegistration23(t, x)
	bad := issueBody23(key, strings.Repeat("a", 129), x.person.Name, x.day)
	bad["terms"].(object)["supervisor"] = x.supervisor
	accessBefore, docketBefore := x.db.Client.HcmPerEntryAccess.Query().CountX(x.ctx), x.db.Client.HcmPerDocket.Query().CountX(x.ctx)
	x.reader.call(t, issuePath, bad, 400)
	checkNoIssue23(t, x, key, issueCounts{accessBefore, docketBefore})
	// 失败后原登记仍可用新请求号重试。
	good := issueBody23(key, x.person.Login, x.person.Name, x.day)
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

// TestPER0034IssuePort 端口在调用方事务内复用直接发单规划并只密封一次。
func TestPER0034IssuePort(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	key := seedRegistration23(t, x)
	port := service.NewIssuePort(x.maker, x.platform.Materials)
	q := service.ManualEntry{RequestID: rand.Text(), Registration: key, Login: x.person.Login, Name: x.person.Name,
		Confirmed: true, Mode: "SELF", Terms: x.terms0037()}
	id := issueThroughPort34(t, x, port, q)
	require.NotZero(t, id)
	d := x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.CaseID(id)).OnlyX(x.ctx)
	require.Equal(t, "FILL", d.Stage)
	require.Equal(t, id, *x.db.Client.HcmPerRegistration.Query().Where(hcmperregistration.RegKey(key)).OnlyX(x.ctx).CaseID)
}

// issueThroughPort34 在调用方持锁事务内走一次直接发单端口。
func issueThroughPort34(t *testing.T, x *formal0037, port *service.IssuePortAdapter, q service.ManualEntry) int64 {
	t.Helper()
	var id int64
	result := roles.AttemptTransaction(x.ctx, x.db.Client, func(tx *ent.Tx) error {
		// 按实际经办账号与企业取锁后再进入发单端口。
		a := x.maker.User
		actor := roles.Actor{TenantID: a.TenantID, BookID: a.BookID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, Choice: a.Choice}
		if _, err := roles.LockPersonnel(x.ctx, tx, actor, roles.AccountOperation{Write: true, Username: q.Login}); err != nil {
			return err
		}
		var err error
		id, err = (service.IssueService{Port: port}).Issue(x.ctx, tx, q)
		return err
	})
	require.NoError(t, result.Err)
	return id
}
