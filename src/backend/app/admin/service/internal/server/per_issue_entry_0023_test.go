// P78 首次发单只从已保存稿进入，开户失败不改变原稿，重传不会重复开户。
package server_test

import (
	"crypto/rand"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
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
