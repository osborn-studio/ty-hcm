// 代录保存、送审、本人确认与到岗前当面核对全部经正式 HTTP 入口完成。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/per"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// witnessCatalog0036 在正式目录上补当面核对动作，代录和核验仍沿用原授权。
func witnessCatalog0036(items []object) []object {
	items = proxyCatalog0036(items)
	fields := object{"confirmation": []string{"read", "write"}}
	for _, key := range []string{"name", "phone", "identity.kind", "identity.number", "bank.name", "bank.number", "bank.holder"} {
		fields[key] = []string{"read"}
	}
	fields["identity.photo"] = []string{"read", "original"}
	fields["bank.photo"] = []string{"read", "original"}
	profile := object{"fields": fields, "states": []string{"ARRIVAL"}}
	return append(items, object{"id": "per.inPerson", "resource": "personnel", "action": "inPerson",
		"name": "当面核对", "objects": items[0]["objects"], "profile": profile})
}

// finalProxy0036 从正式发单创建待代录稿，授予当前经办当面核对职责。
func finalProxy0036(t *testing.T) (*formal0037, *intake0035) {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: witnessCatalog0036})
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "inPerson")
	x.prepareApplicant0037(t, formalApplicant0037{})
	d := x.register0037(t)
	o := &originals21{approvalEnv: x.approvalEnv, store: x.store, d: d}
	o.store.Uses = data.UseGuard{Clock: o, Scopes: o.scopes}
	v := &intake0035{originals21: o, ctx: x.ctx}
	v.store.Session = proxyActor0036(t, v.reader)
	v.platform.Materials = func(int64) data.SecretRepo { return v.store }
	return x, v
}

// finalTarget0036 当前锁内原单的页面版本。
func (v *intake0035) finalTarget0036() object {
	return verifyTarget0036(v.d.Version, v.d.FillEpoch, v.d.RevisionID, v.d.CaseID)
}

// finalSwitch0036 经 HTTP 改为代录并写明原因。
func (v *intake0035) finalSwitch0036(t *testing.T, x *formal0037, reason object) {
	t.Helper()
	v.refresh0037(t)
	q := object{"target": v.finalTarget0036(), "requestId": rand.Text(), "proxy": true, "reason": reason}
	x.reader.call(t, verifyPath+"proxy/switch", q, 200)
	v.refresh0037(t)
	if v.d.FillMode != "PROXY" {
		t.Fatal("代录切换未生效")
	}
}

// finalSave0036 经 HTTP 保存明示的代录资料或提交核验。
func (v *intake0035) finalSave0036(t *testing.T, x *formal0037, values map[string]string, submit bool) {
	t.Helper()
	v.refresh0037(t)
	q := object{"target": v.finalTarget0036(), "requestId": rand.Text()}
	if submit {
		q["submit"] = true
	}
	if len(values) > 0 {
		mask := make([]string, 0, len(values))
		for key := range values {
			mask = append(mask, key)
		}
		q["updateMask"], q["values"] = mask, values
	}
	// 签署重放不得再追加签名。
	receipt := x.reader.call(t, verifyPath+"proxy/save", q, 200)
	if submit {
		require.Equal(t, receipt, x.reader.call(t, verifyPath+"proxy/save", q, 200))
	}
	v.refresh0037(t)
}

// finalUploadBase0036 一次代录照片上传的目标、槽位和文件元数据。
func (v *intake0035) finalUploadBase0036(t *testing.T, kind string, raw []byte) object {
	t.Helper()
	return object{"target": v.finalTarget0036(), "requestId": rand.Text(), "category": kind,
		"sequence": 1, "extension": "png", "edition": v.finalEdition0036(t, kind),
		"size": strconv.Itoa(len(raw)), "digest": fmt.Sprintf("%x", sha256.Sum256(raw))}
}

// finalEdition0036 从当前办理稿读取该项下一版本。
func (v *intake0035) finalEdition0036(t *testing.T, kind string) string {
	t.Helper()
	var c data.FormContent
	ensure(t, json.Unmarshal(v.d.Form, &c))
	if kind == "BANK_CARD" {
		return strconv.FormatInt(c.Card.Edition+1, 10)
	}
	for _, file := range c.Originals.Files {
		if file.Category == kind {
			return strconv.FormatInt(file.Edition+1, 10)
		}
	}
	return "1"
}

// finalUpload0036 经 HTTP 分块上传并归单，返回原件号与版本。
func (v *intake0035) finalUpload0036(t *testing.T, x *formal0037, kind string) (int64, int64, []byte) {
	t.Helper()
	raw := draftImage(t)
	base := v.finalUploadBase0036(t, kind, raw)
	x.reader.call(t, "enterprise-personnel-verify/proxy/upload", selfPhase0037(base, "BEGIN"), 200)
	x.uploadParts0036(t, base, raw)
	done := x.reader.call(t, verifyPath+"proxy/upload", selfPhase0037(base, "ATTACH"), 200)
	require.Equal(t, done, x.reader.call(t, verifyPath+"proxy/upload", selfPhase0037(base, "ATTACH"), 200))
	asset, _ := strconv.ParseInt(fmt.Sprint(done["assetId"]), 10, 64)
	edition, _ := strconv.ParseInt(fmt.Sprint(done["assetEdition"]), 10, 64)
	if asset <= 0 || edition <= 0 {
		t.Fatalf("代录照片未归单：%v", done)
	}
	v.refresh0037(t)
	return asset, edition, raw
}

// uploadParts0036 每一块携带独立摘要。
func (x *formal0037) uploadParts0036(t *testing.T, base object, rest []byte) {
	t.Helper()
	for i := 1; len(rest) > 0; i++ {
		part := rest[:min(len(rest), perstore.ChunkSize)]
		q := selfPhase0037(base, "PART")
		q["ordinal"], q["partDigest"] = i, fmt.Sprintf("%x", sha256.Sum256(part))
		q["content"] = base64.StdEncoding.EncodeToString(part)
		x.reader.call(t, "enterprise-personnel-verify/proxy/upload", q, 200)
		rest = rest[len(part):]
	}
}

// finalAssets0036 代录上传后当前证件和银行卡的原件及版本。
type finalAssets0036 struct {
	id, idEdition     int64 // 证件
	card, cardEdition int64 // 银行卡
}

// finalProxySaveFlow0036 切换代录、上传原件、保存并提交核验。
func finalProxySaveFlow0036(t *testing.T) (*formal0037, *intake0035, finalAssets0036) {
	t.Helper()
	x, v := finalProxy0036(t)
	v.finalSwitch0036(t, x, object{"kind": "NO_LOGIN"})
	// 先保存证件类型，再由原始照片归单写入当前证件集合。
	v.finalSave0036(t, x, x.person.details0037(), false)
	id, idEdition, raw := v.finalUpload0036(t, x, "ID_BOTH")
	v.body = raw
	card, cardEdition, _ := v.finalUpload0036(t, x, "BANK_CARD")
	v.finalSave0036(t, x, nil, true)
	require.Equal(t, "VERIFY", v.d.Stage)
	return x, v, finalAssets0036{id: id, idEdition: idEdition, card: card, cardEdition: cardEdition}
}

// TestPER0036ProxyConfirmHTTP 代录保存后正式送审，本人经专用入口确认后才可到岗。
func TestPER0036ProxyConfirmHTTP(t *testing.T) {
	x, v, _ := finalProxySaveFlow0036(t)
	// 代录提交后本人可在专用入口确认，送审前先取本人登录。
	self := x.activateProxy0036(t, v)
	view := v.selfRead0037(t, self)
	require.Equal(t, "VERIFY", view["stage"])
	verifyAllItems36(t, v)
	v.readDraft0037(t)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	// 送审时仍未确认，本人使用独立登录作答。
	confirm := v.selfAnswerBody0035(t, selfAnswer0035{Action: "CONFIRM", Request: rand.Text()})
	confirmed := self.call(t, "my-entry/answer", confirm, 200)
	require.Equal(t, "", confirmed["state"])
	require.Equal(t, "CONFIRMED", v.selfProxyStatus0035(t).Response)
	require.Equal(t, confirmed, self.call(t, "my-entry/answer", confirm, 200))
	v.refresh0037(t)
	require.Equal(t, "PENDING", v.d.Stage)
	if sent["state"] != "PENDING" {
		t.Fatal("送审未生成独立待办")
	}
}

// activateProxy0036 由用户管理员发一次性凭据，本人设密并独立登录。
func (x *formal0037) activateProxy0036(t *testing.T, v *intake0035) *fixture {
	t.Helper()
	a := x.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(v.d.CaseID)).OnlyX(x.ctx)
	user := x.db.Client.User.GetX(x.ctx, uint32(a.UserID))
	require.NotEqual(t, uint32(a.MemberID), v.store.Session.MembershipID)
	ticket := issue24(t, x.fixture, user.ID, rand.Text())
	password := newAccountInput(t, x.fixture)["password"].(string)
	x.call(t, activationConsumePath, object{"issueNo": ticket.no, "token": ticket.token, "password": password, "requestId": rand.Text()}, 200)
	x.logins = map[string]string{v.d.SubjectKey: password}
	return perLoginHTTP(t, x.fixture, object{"username": *user.Username, "password": password, "grant_type": "password"})
}

// witnessItems0036 对当前照片逐件查看并逐项选择本版结果。
func (v *intake0035) witnessItems0036(t *testing.T, a finalAssets0036) object {
	t.Helper()
	id := viewKeyForAsset36(t, v.originals21, a.id, a.idEdition)
	card := viewKeyForAsset36(t, v.originals21, a.card, a.cardEdition)
	items := object{"phone": object{"generation": 1}, "identity.photo": object{"generation": 1, "readKey": id}, "bank.photo": object{"generation": 1, "readKey": card}}
	// 原件派生项使用对应照片的真实查阅键。
	for _, spec := range photoSpec36 {
		j := v.currentPhoto0037(t, spec.field)
		key := id
		if j.Asset == a.card {
			key = card
		}
		items[spec.item] = object{"generation": j.Generation, "readKey": key}
	}
	require.Len(t, items, len(per.EntryReviewItems(false, false)))
	return items
}

// TestPER0036ProxyWitnessHTTP 未能登录时，到岗前须本人在场并由有权 HR 完整核实。
func TestPER0036ProxyWitnessHTTP(t *testing.T) {
	x, v, assets := finalProxySaveFlow0036(t)
	v.verifyAllEntries37(t)
	v.readDraft0037(t)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	review := v.checker.call(t, verifyPath+"read", object{"caseId": sent["caseId"], "purpose": "APPROVAL"}, 200)
	require.Equal(t, "NO_LOGIN", review["proxyReason"])
	require.Equal(t, "本人未确认", review["confirmation"])
	require.Empty(t, review["values"])
	v.approvalPhoto0036(t, sent)
	approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	v.refresh0037(t)
	require.Equal(t, "ARRIVAL", v.d.Stage)
	// 已获审批权的其他人未取得当面看卡权。
	v.checker.call(t, verifyPath+"material/view", object{"caseId": fmt.Sprint(v.d.CaseID), "assetId": fmt.Sprint(assets.card), "edition": fmt.Sprint(assets.cardEdition)}, 403)
	q := object{"caseId": sent["caseId"], "purpose": "WITNESS"}
	v.checker.call(t, verifyPath+"read", q, 403)
	meeting := v.reader.call(t, verifyPath+"read", q, 200)
	require.Len(t, meeting["originals"], 2)
	require.Equal(t, x.person.Card, meeting["values"].(object)["bank.number"])
	v.checkWitness0036(t, x, assets)
}

// checkWitness0036 本人无法登录须由有权人员说明，错误版本不能沿用。
func (v *intake0035) checkWitness0036(t *testing.T, x *formal0037, assets finalAssets0036) {
	t.Helper()
	items := v.witnessItems0036(t, assets)
	q := object{"target": v.finalTarget0036(), "items": items, "requestId": rand.Text()}
	x.reader.call(t, verifyPath+"proxy/witness", q, 400)
	q["loginReason"] = "本人现场声明登录设备无法使用"
	q["target"].(object)["version"] = fmt.Sprint(v.d.Version - 1)
	x.reader.call(t, verifyPath+"proxy/witness", q, 409)
	q["target"] = v.finalTarget0036()
	// 错用身份证的展示记录不能代替银行卡核对。
	bank := items["bank.number"]
	items["bank.number"] = items["identity.number"]
	x.reader.call(t, verifyPath+"proxy/witness", q, 409)
	items["bank.number"] = bank
	receipt := x.reader.call(t, verifyPath+"proxy/witness", q, 200)
	require.Equal(t, "已当面核对", receipt["confirmation"])
	require.Equal(t, receipt, x.reader.call(t, verifyPath+"proxy/witness", q, 200))
}

// approvalPhoto0036 按当前件验真，单独下载不允许批准。
func (v *intake0035) approvalPhoto0036(t *testing.T, sent object) {
	t.Helper()
	original := v.viewTarget()
	original["readKey"] = v.viewOriginal21(t, original)
	v.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 400)
	v.checker.call(t, verifyPath+"original/shown", original, 200)
}

// TestPER0036ProxyDisputeHTTP 不能用无关的改动消掉异议，改好后本人须再确认。
func TestPER0036ProxyDisputeHTTP(t *testing.T) {
	x, v, _ := finalProxySaveFlow0036(t)
	self := x.activateProxy0036(t, v)
	dispute := v.selfAnswerBody0035(t, selfAnswer0035{Action: "DISPUTE", Fields: []string{"phone"}, Reason: "电话有误"})
	self.call(t, "my-entry/answer", dispute, 200)
	v.refresh0037(t)
	// 仅改姓名仍未解决电话异议。
	q := object{"target": v.finalTarget0036(), "requestId": rand.Text(), "submit": true, "correctionReason": "当面确认后已订正", "updateMask": []string{"name"}, "values": object{"name": "另一合成姓名"}}
	x.reader.call(t, verifyPath+"proxy/save", q, 409)
	require.Equal(t, "DISPUTED", v.selfProxyStatus0035(t).Response)
	// 按原异议修改并留因后仍需本人的独立认可。
	q["updateMask"], q["values"] = []string{"phone"}, object{"phone": "+8613912345678"}
	x.reader.call(t, verifyPath+"proxy/save", q, 200)
	require.Equal(t, "CORRECTED", v.selfProxyStatus0035(t).Response)
	selfProxyReason0035(t, v)
	self.call(t, "my-entry/answer", v.selfAnswerBody0035(t, selfAnswer0035{Action: "CONFIRM"}), 200)
	require.Equal(t, "CONFIRMED", v.selfProxyStatus0035(t).Response)
}
