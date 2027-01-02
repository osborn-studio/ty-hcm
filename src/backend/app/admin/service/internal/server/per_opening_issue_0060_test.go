// 先送核名单再向其他公司发起入职，按已核人员根互斥，退回后才允许发单。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	use "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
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
	out := x.reader.call(t, issuePath, issueBodyForCompany23(x, in), 409)
	require.Equal(t, before, counts57(t, x))
	x.openingHint60(t, in, root.PersonKey, out)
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

// openingHint60 名单由发单人本人送交时写明在等什么和下一步，其他情况不说明。
func (x *formal0037) openingHint60(t *testing.T, in issueInput23, key string, out object) {
	t.Helper()
	require.Equal(t, "PER_CONFLICT", out["reason"])
	require.Equal(t, "该员工在你送交的在职名单里，还在等另一位 HR 核对。核对有结果后再发起入职。", out["message"])
	x.hiddenOpening60(t, in, key)
}

// hiddenOpening60 名单属于别的门店或别的经办人时，只给通用转办提示，不说明是名单在待核。
func (x *formal0037) hiddenOpening60(t *testing.T, in issueInput23, key string) {
	t.Helper()
	db := x.db.Client
	// 只需要另一家门店存在，不复用会重建乙公司岗位的接收店造数。
	db.OrgUnit.Create().SetTenantID(1).SetID(4002).SetCode("S2").SetName("二店").SetType("DIVISION").ExecX(x.ctx)
	doc := db.HcmPerDocket.Query().Where(d.SubjectKey(key), d.Kind("REVIEW"), d.Stage("REVIEW")).OnlyX(x.ctx)
	// 成员和绑定账号须成对属于同一位真实办理人，数据库会拒绝错配。
	user := x.checkerHR.User.UserID
	other := db.HcmPersonBinding.Query().Where(binding.UserID(int64(user)), binding.EndedAtIsNil()).OnlyX(x.ctx)
	mate := db.Membership.Query().Where(membership.TenantID(1), membership.UserID(user)).OnlyX(x.ctx)
	cases := map[string]*ent.HcmPerDocketUpdateOne{
		"异店": db.HcmPerDocket.UpdateOne(doc).SetOrgID(4002),
		"他人": db.HcmPerDocket.UpdateOne(doc).SetOwnerMember(int64(mate.ID)).SetOwnerBindingID(other.ID),
	}
	for name, change := range cases {
		change.ExecX(x.ctx)
		out := x.reader.call(t, issuePath, issueBodyForCompany23(x, in), 409)
		require.Equal(t, "请联系有权限的 HR 办理", out["message"], name)
		// 每种情况单独还原，避免前一种遮住后一种。
		db.HcmPerDocket.UpdateOne(doc).SetOrgID(doc.OrgID).SetOwnerMember(doc.OwnerMember).SetOwnerBindingID(doc.OwnerBindingID).ExecX(x.ctx)
	}
}
