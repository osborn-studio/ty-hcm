// 更正证明由正式上传入口归单，核看与审批均绑定同一份原件。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	view "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/directory"
)

// materialSession26 使用正式入职、直授和同名派单，不预写任何更正材料。
func materialSession26(t *testing.T) *formal0037 {
	x := startNameFormalWith0037(t, materialCatalog26)
	x.store.Reviewers = directory.DispatchNameReviewers
	profileRule26(t, x)
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	return x
}

// TestPER0026NameMaterialHTTP 改名命中另一在职员工，先核清再看证明，按工号核对名册。
func TestPER0026NameMaterialHTTP(t *testing.T) {
	x := materialSession26(t)
	tc := identityCase26{field: "NAME", value: "合成更正姓名"}
	target := x.employ0037(t, formalApplicant0037{Name: "合成原姓名"})
	candidate := x.employ0037(t, formalApplicant0037{Name: tc.value})
	staff := x.dailyPerson26(t, "合成原姓名", "")["staffNo"].(string)
	require.NotEmpty(t, staff)
	x.materialCorrection26(t, target.PersonID, candidate.PersonID, tc)
	require.Equal(t, tc.value, x.dailyPerson26(t, tc.value, staff)["name"])
}

// dailyPerson26 名册按业务日读正式工作，同名时另核工号。
func (x *formal0037) dailyPerson26(t *testing.T, name, staff string) object {
	q := object{"day": x.today0037(), "tab": "ACTIVE", "search": name}
	rows := x.reader.call(t, dailyPath61+"list", q, 200)["items"].([]any)
	// 只认本次工作的工号，不采信同名候选。
	for _, item := range rows {
		fields := item.(object)["fields"].(object)
		if fields["name"] == name && (staff == "" || fields["staffNo"] == staff) {
			return fields
		}
	}
	t.Fatal("名册未返回更正人员")
	return nil
}

// materialCorrection26 以次日更正区分历史与现行版本。
func (x *formal0037) materialCorrection26(t *testing.T, person, candidate int64, tc identityCase26) {
	day := x.today0037()
	old := currentItems26(t, x.readCurrent26(t, person, day, 200))[tc.field]
	x.nextDay26(t, day)
	x.adoptMaterial26(t, person, candidate, tc)
	now := currentItems26(t, x.readCurrent26(t, person, x.today0037(), 200))[tc.field]
	// 历史只补记新版本生效时刻，不丢失旧版来源或改写原值。
	require.Empty(t, old["activeUntil"])
	require.NotEmpty(t, now["activeFrom"])
	old["activeUntil"] = now["activeFrom"]
	require.Equal(t, old, currentItems26(t, x.readCurrent26(t, person, day, 200))[tc.field])
	require.Equal(t, fmt.Sprint(x.current26(t, person, tc.field).ID), now["profileId"])
	require.NotEqual(t, old["profileId"], now["profileId"])
}

// adoptMaterial26 经办、同名核对与独立审批在同一稿上完成。
func (x *formal0037) adoptMaterial26(t *testing.T, person, candidate int64, tc identityCase26) {
	before := x.current26(t, person, tc.field)
	raw := draftImage(t)
	out, receipt := x.submitMaterial26(t, person, tc, raw)
	require.Equal(t, before.ID, x.current26(t, person, tc.field).ID)
	// 同名未消除前，不能直接审批采用。
	if candidate != 0 {
		x.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 409)
		checkNameTask26(t, x, candidate, out)
	}
	x.approveMaterial26(t, out, receipt, raw)
	x.assertIdentity26(t, tc, before, out)
	// 旧版密文、修订与截止仍可追溯，不能把新值覆盖到旧行。
	old := x.db.Client.HcmPerProfile.GetX(x.ctx, before.ID)
	require.Equal(t, before.SecretID, old.SecretID)
	require.Equal(t, before.RevisionID, old.RevisionID)
	require.Equal(t, x.current26(t, person, tc.field).ActiveFrom, *old.ActiveUntil)
}

// submitMaterial26 只交证明原件号及版本，服务端从归单回执反查修订。
func (x *formal0037) submitMaterial26(t *testing.T, person int64, tc identityCase26, raw []byte) (object, object) {
	basis := x.basisProfile26(t, person, tc.field)
	base := cardUploadBase27(cardUpload27Input{personID: fmt.Sprint(person), basis: basis["basis"].(string), requestID: rand.Text(), edition: 1, raw: raw})
	base["purpose"], base["category"] = tc.field, "PROOF"
	receipt := runMaterialUpload27(t, x.reader, base, raw)
	in := object{"personId": fmt.Sprint(person), "field": tc.field, "value": tc.value, "basis": basis["basis"], "reason": "本人提交资料更正", "requestId": rand.Text(),
		"proofId": receipt["assetId"], "proofEdition": receipt["assetEdition"]}
	// 改证件须重新提交证件种类和有效期。
	if tc.kind != "" {
		in["kind"], in["expiry"] = tc.kind, "2030-12-31"
	}
	// 错版和混入直传内容均不能消耗正确的归单证明。
	x.invalidProof26(t, in)
	out := x.reader.call(t, profilePath26+"identity", in, 200)
	require.Equal(t, "PENDING", out["state"])
	require.Equal(t, receipt["caseId"], out["caseId"])
	require.Equal(t, receipt["revisionId"], out["revisionId"])
	require.Equal(t, out, x.reader.call(t, profilePath26+"identity", in, 200))
	return out, receipt
}

// approveMaterial26 审批人逐字节核对原件，下载未展示仍不允许批准。
func (x *formal0037) approveMaterial26(t *testing.T, out, receipt object, raw []byte) {
	q := object{"caseId": out["caseId"], "assetId": receipt["assetId"], "edition": receipt["assetEdition"]}
	x.reader.call(t, verifyPath+"original/view", q, 403)
	o := originals21{approvalEnv: x.approvalEnv, body: raw}
	q["readKey"] = o.viewOriginal21(t, q)
	x.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 400)
	x.checker.call(t, verifyPath+"original/shown", q, 200)
	approveIdentityCase26(t, x, out)
}

// materialCatalog26 只给名册经办授予证件号读取资格。
func materialCatalog26(items []object) []object {
	rows := dailyCatalog61(profileNameCatalog26(items))
	for _, row := range rows {
		// 明确到证件号码，不开放照片。
		if row["id"] == "per.handle" {
			row["profile"].(object)["fields"].(object)["identity.number"] = []string{"read"}
		}
	}
	return rows
}

// TestPER0026DocumentMaterialHTTP 改证件批准后仅在有权详情显示新号码，旧号码留在原版本。
func TestPER0026DocumentMaterialHTTP(t *testing.T) {
	x := materialSession26(t)
	tc := identityCase26{field: "ID", kind: "CN_ID", value: document0037(90)}
	job := x.employ0037(t, formalApplicant0037{Name: "合成改证", Identity: document0037(71)})
	x.adoptMaterial26(t, job.PersonID, 0, tc)
	// 列表不返回号码，详情需按同一过滤条件和快照读取。
	q := object{"day": x.today0037(), "tab": "ACTIVE", "search": "合成改证"}
	page := x.reader.call(t, dailyPath61+"list", q, 200)
	row := oneRoster(t, page)
	require.NotContains(t, row["fields"], "identity.number")
	q["snapshot"], q["key"] = page["snapshot"], row["key"]
	detail := oneRoster(t, x.reader.call(t, dailyPath61+"detail", q, 200))
	// 只打开详情不算查看，点「查看」后才留下一条指向新密文的记录。
	current := x.current26(t, job.PersonID, "ID")
	require.Zero(t, x.db.Client.HcmPerViewLog.Query().Where(view.SecretID(*current.SecretID), view.Purpose("DETAIL"), view.Phase("GRANTED")).CountX(x.ctx))
	require.Equal(t, tc.value, x.openMasked16(t, q, detail, "identity.number"))
	require.Equal(t, 1, x.db.Client.HcmPerViewLog.Query().Where(view.SecretID(*current.SecretID), view.Purpose("DETAIL"), view.Phase("GRANTED")).CountX(x.ctx))
}

// TestPER0026DocumentMaterialHistoryHTTP 跨业务日复核旧证件版本及其来源。
func TestPER0026DocumentMaterialHistoryHTTP(t *testing.T) {
	x := materialSession26(t)
	job := x.employ0037(t, formalApplicant0037{Name: "合成改证", Identity: document0037(71)})
	x.materialCorrection26(t, job.PersonID, 0, identityCase26{field: "ID", kind: "CN_ID", value: document0037(90)})
}

// invalidProof26 校验过期版次及两种来源互斥，失败时不产生审批。
func (x *formal0037) invalidProof26(t *testing.T, in object) {
	wrong := clone27(in)
	wrong["proofEdition"] = "2"
	x.reader.call(t, profilePath26+"identity", wrong, 409)
	mixed := clone27(in)
	mixed["proof"], mixed["extension"] = draftImage(t), "png"
	x.reader.call(t, profilePath26+"identity", mixed, 400)
}
