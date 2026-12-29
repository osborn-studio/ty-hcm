// 返聘必须按已离职档案和有效绑定核对，原册经办跨次回取原安排。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPERPage0005OldStaff 无预分配登记号的原册核对也能跨次按原文发单。
func TestPERPage0005OldStaff(t *testing.T) {
	z := startFormal0037(t).beginOldStaff0030(t)
	delete(z.issue, "registration")
	z.attach0030(t)
	done := z.checker.call(t, oldStaffPath+"decide", z.check0030(t), 200)
	q := object{"revisionId": done["revisionId"], "expectedVersion": done["version"], "issueOnly": true}
	// 独立核对人即使知道案号也不能取回经办工资和账号。
	z.checker.call(t, oldStaffPath+"view", q, 403)
	v := z.reader.call(t, oldStaffPath+"view", q, 200)
	require.Empty(t, v["content"])
	in := v["issue"].(object)
	require.Equal(t, z.issue["login"], in["login"])
	require.NotEmpty(t, in["registration"])
	z.issue["registration"] = in["registration"]
	require.Equal(t, z.issue, in)
	z.reader.call(t, issuePath, in, 200)
}

// TestPERPage0005Rehire 同名及跨权限均不能暴露账号绑定。
func TestPERPage0005Rehire(t *testing.T) {
	a, _ := confirmedRehire51(t)
	orig := a.person
	const path = "enterprise-personnel/drafts/login"
	q := object{"company": "co1", "store": "4001", "name": orig.Name, "login": orig.Login, "rehireEmploymentNo": a.job.EmploymentNo}
	require.Equal(t, object{"state": "TAKEN"}, a.reader.call(t, path, q, 200))
	a.grant52(t, a.maker.User.UserID, "roster")
	v := a.reader.call(t, path, q, 200)
	require.Equal(t, "REUSE", v["binding"])
	require.Empty(t, v["registration"])
	// 不能仅凭工作编号向其他姓名透露账号。
	q["name"] = "其他合成人"
	require.Equal(t, object{"state": "TAKEN"}, a.reader.call(t, path, q, 200))
	a.prepareApplicant0037(t, formalApplicant0037{Existing: a.job.PersonID, Entry: a.today0037()})
	a.manager0037(t)
	in := a.issueRequest0037("return")
	delete(in, "registration")
	in["login"], in["name"], in["rehireEmploymentNo"] = orig.Login, orig.Name, a.job.EmploymentNo
	out := a.reader.call(t, issuePath, in, 200)
	require.Equal(t, out, a.reader.call(t, issuePath, in, 200))
}

// TestPERPage0005RehireDraft 原档不能在草稿发起阶段被换成另一个人。
func TestPERPage0005RehireDraft(t *testing.T) {
	a, _ := confirmedRehire51(t)
	a.grant52(t, a.maker.User.UserID, "roster")
	orig := a.person
	q := pageDraftInput()
	q["content"].(object)["rehireEmploymentNo"] = a.job.EmploymentNo
	got := a.reader.call(t, pageDraftPath+"create", q, 200)
	read := a.reader.call(t, pageDraftPath+"read", object{"target": got["target"]}, 200)
	require.Equal(t, a.job.EmploymentNo, read["content"].(object)["rehireEmploymentNo"])
	// 提交时必须仍然指定同一份原工作。
	a.prepareApplicant0037(t, formalApplicant0037{Existing: a.job.PersonID, Entry: a.today0037()})
	a.manager0037(t)
	in := a.issueRequest0037(got["registration"].(string))
	in["draft"], in["login"], in["name"] = got["target"], orig.Login, orig.Name
	a.reader.call(t, issuePath, in, 409)
	in["rehireEmploymentNo"] = a.job.EmploymentNo
	sent := a.reader.call(t, issuePath, in, 200)
	require.Equal(t, got["caseId"], sent["caseId"])
	require.Equal(t, sent, a.reader.call(t, issuePath, in, 200))
}
