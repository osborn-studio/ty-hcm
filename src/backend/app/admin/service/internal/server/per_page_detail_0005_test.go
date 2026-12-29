// 用真实启用和到岗工作验证日行定位、备注和照片授权。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	emp "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	use "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
)

// detailCatalog5 独立增加备注写入和证件查看。
func detailCatalog5(rows []object) []object {
	rows = detailCatalog3(rows)
	for _, row := range rows {
		if row["action"] == "handle" {
			fields := row["profile"].(object)["fields"].(object)
			fields["identity.photo"], fields["bank.photo"] = []string{"original"}, []string{"original"}
			for _, k := range []string{"identity.kind", "identity.number", "bank.holder"} {
				fields[k] = []string{"read"}
			}
		}
	}
	note := object{"fields": object{"note": []string{"write"}}, "states": []string{"STATELESS"}}
	return append(rows, object{"id": "per.note", "resource": "personnel", "action": "note", "name": "员工备注", "objects": rows[0]["objects"], "profile": note})
}

// detailRow5 从同一查询找到本工作。
func detailRow5(t *testing.T, x *formal0037, name string) (object, object) {
	t.Helper()
	q := object{"day": x.day, "tab": "ACTIVE", "search": name}
	p := x.reader.call(t, dailyPath61+"list", q, 200)
	row := p["items"].([]any)[0].(object)
	q["snapshot"], q["key"] = p["snapshot"], row["key"]
	v := x.reader.call(t, dailyPath61+"detail", q, 200)
	return q, v["items"].([]any)[0].(object)
}

// TestPERPage0005Detail 独立授权的在职手机、证件、持卡人，未授写权没有备注定位。
func TestPERPage0005Detail(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: detailCatalog5})
	openFirst60(t, x)
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	_, row := detailRow5(t, x, "合成上级")
	fields := row["fields"].(object)
	require.Equal(t, "13800000001", fields["phone"])
	require.Equal(t, "合成上级", fields["bank.holder"])
	require.NotEmpty(t, fields["identity.kind"])
	require.NotContains(t, row, "noteTarget")
	require.NotContains(t, row, "photoTargets")
	require.NotContains(t, row, "actions")
}

// TestPERPage0005Note 按日行写入，版本回读和伪造行键拒绝。
func TestPERPage0005Note(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: detailCatalog5})
	openFirst60(t, x)
	for _, a := range []string{"handle", "note"} {
		perDirect(t, x.fixture, x.maker.User.UserID, a)
	}
	q, row := detailRow5(t, x, "合成上级")
	require.Contains(t, row["actions"], "note")
	require.Equal(t, q, row["noteTarget"])
	in := object{"daily": row["noteTarget"], "requestId": rand.Text(), "updateMask": "note", "expectedVersion": "0", "note": "早班"}
	got := x.reader.call(t, rosterPath+"note", in, 200)
	require.Equal(t, "1", got["version"])
	// 旧快照仍有效时，冲突回查必须能读到最新备注。
	again := x.reader.call(t, dailyPath61+"detail", q, 200)
	require.Equal(t, "早班", again["items"].([]any)[0].(object)["note"])
	_, fresh := detailRow5(t, x, "合成上级")
	require.Equal(t, "早班", fresh["note"])
	x.missingNoteUse5(t)
	q["key"] = "other"
	in["daily"] = q
	x.reader.call(t, rosterPath+"note", in, 403)
}

// missingNoteUse5 备注用途缺失时不显示内容、版本及写入入口，其他获权资料仍可读取。
func (x *formal0037) missingNoteUse5(t *testing.T) {
	t.Helper()
	note := x.db.Client.HcmPerNote.Query().OnlyX(x.ctx)
	require.NotNil(t, note.SecretID)
	require.Equal(t, 1, x.db.Client.HcmPerRetention.Delete().Where(use.SecretID(*note.SecretID)).ExecX(x.ctx))
	_, row := detailRow5(t, x, "合成上级")
	for _, field := range []string{"note", "noteVersion", "noteTarget"} {
		require.NotContains(t, row, field)
	}
	require.Empty(t, row["actions"])
	require.NotEmpty(t, row["fields"].(object)["phone"])
}

// TestPERPage0005Restricted 未授权原件、持卡人、证件和备注定位不应出现。
func TestPERPage0005Restricted(t *testing.T) {
	_, row := pageRoster3(t, dailyCatalog61)
	for _, key := range []string{"identity.kind", "identity.number", "bank.holder", "identity.missing"} {
		require.NotContains(t, row["fields"], key)
	}
	for _, key := range []string{"photoTargets", "noteTarget", "personId"} {
		require.NotContains(t, row, key)
	}
}

// TestPERPage0005Photos 获取当份工作受控原件，完整展示后按原键留痕。
func TestPERPage0005Photos(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: detailCatalog5})
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	v, ap := x.approve0037(t, x.register0037(t))
	x.arrive0037(t, v, ap)
	q, row := detailRow5(t, x, x.person.Name)
	require.NotEmpty(t, row["photoTargets"])
	target := row["photoTargets"].([]any)[0].(object)
	body := object{"caseId": target["caseId"], "assetId": target["assetId"], "edition": target["edition"], "daily": q}
	got := x.reader.call(t, verifyPath+"material/view", body, 200)
	require.NotEmpty(t, got["readKey"])
	body["readKey"] = got["readKey"]
	x.reader.call(t, verifyPath+"material/shown", body, 200)
	// 另一人不能重用原查看定位。
	delete(body, "readKey")
	x.checker.call(t, verifyPath+"material/view", body, 403)
}

// TestPERPage0005Actions 修改及档案范围分别授权。
func TestPERPage0005Actions(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: func(rows []object) []object { return detailCatalog5(pairCatalog29(phoneCatalog26(rows))) }})
	pairOffice29(t, x)
	job := openFirst60(t, x)
	for _, a := range []string{"handle", "phone_edit"} {
		perDirect(t, x.fixture, x.maker.User.UserID, a)
	}
	_, item := detailRow5(t, x, "合成上级")
	require.Equal(t, fmt.Sprint(job.PersonID), item["personId"])
	require.ElementsMatch(t, []any{"changePhone", "MERGE"}, item["actions"])
	// 档案合并使用永久号和授权对象，不能把人员主键当成档案号。
	require.Equal(t, x.db.Client.HcmPerPerson.GetX(x.ctx, job.PersonID).PersonNo, item["personNo"])
	require.Equal(t, "a", item["recordObjectId"])
}

// TestPERPage0005Split 已合并工作只提供可办理的反向档案和最近有效修订。
func TestPERPage0005Split(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: func(rows []object) []object { return detailCatalog5(pairCatalog29(rows)) }})
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成合并", "requestId": rand.Text()}
	merged := pairApply29(t, x, q)
	x.supervisorNumber5(t)
	// 合并后的主档必须与拆回方向一致。
	_, row := detailRow5(t, x, b.DisplayName)
	require.Contains(t, row["actions"], "SPLIT")
	require.Equal(t, b.PersonNo, row["personNo"])
	require.Equal(t, object{a.PersonNo: merged["revisionId"]}, row["splitRevisions"])
}

// supervisorNumber5 补齐双公司夹具中仅用于主管签核的第二份工作的工号。
func (x *formal0037) supervisorNumber5(t *testing.T) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	j := db.HcmPerEmployment.Query().Where(emp.EmploymentNo("SUP-CO2")).OnlyX(ctx)
	p := db.HcmPerPerson.GetX(ctx, j.PersonID)
	// 主管支撑段只给岗位，日名册另要求连续的在职状态。
	db.HcmPerTerm.Create().SetTenantID(j.TenantID).SetOriginBookID(j.OriginBookID).SetRevisionID(j.RevisionID).SetEmploymentID(j.ID).SetAxis("STATUS").SetValueKey("REGULAR").SetProofRef(j.RelationProof).SetValidFrom(j.ValidFrom).ExecX(ctx)
	o := db.HcmPerStaffOwner.Create().SetTenantID(j.TenantID).SetCompanyKey(j.EmployerKey).SetSubjectKey(p.PersonKey).SetStaffNo("SUP05").SetProofKey("history").SetRevisionID(j.RevisionID).SaveX(ctx)
	db.HcmPerStaffUse.Create().SetTenantID(j.TenantID).SetOriginBookID(j.OriginBookID).SetCompanyKey(j.EmployerKey).SetPersonID(p.ID).SetOwnerID(o.ID).SetRole("WORK").SetEmploymentID(j.ID).SetRevisionID(j.RevisionID).SetValidFrom(j.ValidFrom).ExecX(ctx)
}
