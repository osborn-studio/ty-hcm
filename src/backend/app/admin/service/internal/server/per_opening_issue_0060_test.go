// 先送核名单再向其他公司发起入职，按已核人员根互斥，退回后才允许发单。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	use "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"testing"
)

// TestPER0060OpeningBeforeIssue 甲公司补缺在办时，乙公司通过合并前旧档也不能发单。
func TestPER0060OpeningBeforeIssue(t *testing.T) {
	x := startFormal0037(t)
	job := x.employ0037(t, formalApplicant0037{})
	x.secondCompany0037(t)
	root := x.db.Client.HcmPerPerson.GetX(x.ctx, job.PersonID)
	old := mergedPerson23(x, root, "opening-old-60", "P0098")
	in := issueInput23{Key: "reg-" + rand.Text(), Login: x.person.Login, Name: x.person.Name, Company: "co2", Position: "post2"}
	seedVerifiedSubject23(t, x, old.PersonKey, in)
	sent := submitIssuedSupplement60(t, x, job.ID)
	require.True(t, x.db.Client.HcmPerDocket.Query().Where(d.SubjectKey(root.PersonKey), d.Stage("REVIEW")).ExistX(x.ctx))
	before := counts57(t, x)
	x.reader.call(t, issuePath, issueBodyForCompany23(x, in), 409)
	require.Equal(t, before, counts57(t, x))
	// 退回只解除在办，不能替乙公司发单或再创建账号。
	check := openingCheck60(sent)
	check["decision"], check["returnReason"] = "RETURN", "原公司补缺资料待核实"
	require.Equal(t, "RETURNED", x.checker.call(t, openingPath60+"review", check, 200)["state"])
	require.Equal(t, "FILL", x.reader.call(t, issuePath, issueBodyForCompany23(x, in), 200)["state"])
	assertCounts58(t, x, before.users, before.access+1)
}

// submitIssuedSupplement60 由已正式入职的员工按原工号提交本公司补缺。
func submitIssuedSupplement60(t *testing.T, x *formal0037, id int64) object {
	t.Helper()
	p := x.person
	link := x.db.Client.HcmPerStaffUse.Query().Where(use.EmploymentID(id), use.Role("WORK")).OnlyX(x.ctx)
	no := x.db.Client.HcmPerStaffOwner.GetX(x.ctx, link.OwnerID).StaffNo
	row := missingRow60()
	row[0], row[1], row[2], row[3], row[4] = p.Name, p.Phone, "身份证", p.Identity, no
	row[12], row[13] = p.Bank, p.Card
	return submitSupplement60(t, x, supplementFile60(t, row))
}
