// 档案清单与资料更正按获权的实际经办账号读取。
package server_test

import (
	"crypto/rand"
	"fmt"
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPERPage0005Slots 本人重新进入时可以按原槽位续传，其他资料不会混入。
func TestPERPage0005Slots(t *testing.T) {
	x := materialSession26(t)
	id := x.employ0037(t, formalApplicant0037{Name: "合成新证明"}).PersonID
	basis := x.basisProfile26(t, id, "ID")
	raw := draftImage(t)
	base := cardUploadBase27(cardUpload27Input{personID: fmt.Sprint(id), basis: basis["basis"].(string), requestID: rand.Text(), edition: 1, raw: raw})
	base["purpose"], base["category"] = "ID", "PROOF"
	receipt := runMaterialUpload27(t, x.reader, base, raw)
	// 读取已归单版本不产生新的上传命令。
	view := x.basisProfile26(t, id, "ID")
	require.Len(t, view["materials"], 1)
	item := view["materials"].([]any)[0].(object)
	require.Equal(t, receipt["assetId"], item["assetId"])
	require.Equal(t, receipt["assetEdition"], item["edition"])
	require.Equal(t, "PROOF", item["category"])
	require.Empty(t, x.basisProfile26(t, id, "NAME")["materials"])
}

// TestPERPage0005Inventory 逐份工作列出真实原属、姓名、工号和期间。
func TestPERPage0005Inventory(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: func(r []object) []object { return detailCatalog5(pairCatalog29(r)) }})
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "本人核实合成归属", "requestId": rand.Text()}
	draft := x.reader.call(t, pairPath29+"open", q, 200)
	target := object{"caseId": draft["caseId"], "revisionId": draft["revisionId"]}
	x.checker.call(t, pairPath29+"inspect", target, 403)
	z := x.reader.call(t, pairPath29+"inspect", target, 200)
	// 清单的归属必须能够唯一对应原始工作。
	job := z["fromArchive"].(object)["jobs"].([]any)[0].(object)
	require.NotEmpty(t, job["reference"])
	checkOrigin5(t, z, job, a.PersonNo)
	x.resumeDraft5(t, a.DisplayName, draft)
}

// resumeDraft5 从员工详情重新进入本人未送审的待补证申请。
func (x *formal0037) resumeDraft5(t *testing.T, name string, draft object) {
	t.Helper()
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	x.supervisorNumber5(t)
	_, row := detailRow5(t, x, name)
	require.Len(t, row["recordDrafts"], 1)
	item := row["recordDrafts"].([]any)[0].(object)
	require.Equal(t, draft["caseId"], item["caseId"])
	require.Equal(t, draft["revisionId"], item["revisionId"])
}

// checkOrigin5 防止按清单顺序推测工作归属。
func checkOrigin5(t *testing.T, z, job object, origin string) {
	t.Helper()
	for _, v := range z["items"].([]any) {
		i := v.(object)
		if i["category"] != "EMPLOYMENT" || i["reference"] != job["reference"] {
			continue
		}
		require.Equal(t, origin, i["original"])
		require.Equal(t, z["fromArchive"].(object)["name"], i["name"])
		require.Equal(t, job["staffNumber"], i["staffNumber"])
		require.Equal(t, job["validFrom"], i["validFrom"])
		return
	}
	t.Fatal("工作原属记录缺失")
}

// TestPERPage0005DocumentConflict 证件命中另一根时只说明重复，不交付另一份档案。
func TestPERPage0005DocumentConflict(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: profileCatalog26})
	profileRule26(t, x)
	one := x.employ0037(t, formalApplicant0037{})
	x.employ0037(t, formalApplicant0037{})
	in := x.identityInputFor26(t, one.PersonID, "ID", object{"value": document0037(2)})
	v := x.reader.call(t, profilePath26+"identity", in, 409)
	require.Equal(t, "PER_DOCUMENT_DUPLICATE", v["reason"])
	require.NotContains(t, v, "personId")
}

// TestPERPage0005CardConflict 只在双方均获权的办理清单上提示整卡不一致。
func TestPERPage0005CardConflict(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a := x.employ0037(t, formalApplicant0037{Card: "000012345678"})
	b := x.employ0037(t, formalApplicant0037{Company: "co2", Card: "000087654321"})
	pairOffice29(t, x)
	db := x.db.Client.HcmPerPerson
	from, to := db.GetX(x.ctx, a.PersonID), db.GetX(x.ctx, b.PersonID)
	q := object{"kind": "MERGE", "fromNumber": from.PersonNo, "toNumber": to.PersonNo, "objectId": "a", "reason": "核实合成整卡", "requestId": rand.Text()}
	draft := x.reader.call(t, pairPath29+"open", q, 200)
	// 申请保留草稿，不能向未获权人提示是否同卡。
	target := object{"caseId": draft["caseId"], "revisionId": draft["revisionId"]}
	x.checker.call(t, pairPath29+"inspect", target, 403)
	v := x.reader.call(t, pairPath29+"inspect", target, 409)
	require.Equal(t, "PER_RECORD_CARD_MISMATCH", v["reason"])
	require.NotContains(t, v, "number")
}

// TestPERPage0005CardSlot 经办可以重取本次换卡原件版，不能读出原件内容。
func TestPERPage0005CardSlot(t *testing.T) {
	c := newCardCase27(t)
	u := c.uploadCard27(t, 1, draftImage(t))
	v := c.x.reader.call(t, cardPath27+"basis", c.read, 200)
	require.Len(t, v["materials"], 1)
	slot := v["materials"].([]any)[0].(object)
	require.Equal(t, u["assetId"], slot["assetId"])
	require.Equal(t, "BANK_CARD", slot["category"])
	require.NotContains(t, slot, "content")
}
