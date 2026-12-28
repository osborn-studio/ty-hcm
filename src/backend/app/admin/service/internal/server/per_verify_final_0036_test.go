// 代录保存、送审、本人确认与到岗前当面核对全部经正式 HTTP 入口完成。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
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
	callVerify0036(t, x, "proxy/switch", q, 200)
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
	receipt := callVerify0036(t, x, "proxy/save", q, 200)
	if submit {
		require.Equal(t, receipt, callVerify0036(t, x, "proxy/save", q, 200))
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
	rest := raw
	for i := 1; len(rest) > 0; i++ {
		part := rest[:min(len(rest), perstore.ChunkSize)]
		q := selfPhase0037(base, "PART")
		q["ordinal"], q["partDigest"] = i, fmt.Sprintf("%x", sha256.Sum256(part))
		q["content"] = base64.StdEncoding.EncodeToString(part)
		x.reader.call(t, "enterprise-personnel-verify/proxy/upload", q, 200)
		rest = rest[len(part):]
	}
	done := callVerify0036(t, x, "proxy/upload", selfPhase0037(base, "ATTACH"), 200)
	require.Equal(t, done, callVerify0036(t, x, "proxy/upload", selfPhase0037(base, "ATTACH"), 200))
	asset, _ := strconv.ParseInt(fmt.Sprint(done["assetId"]), 10, 64)
	edition, _ := strconv.ParseInt(fmt.Sprint(done["assetEdition"]), 10, 64)
	if asset <= 0 || edition <= 0 {
		t.Fatalf("代录照片未归单：%v", done)
	}
	v.refresh0037(t)
	return asset, edition, raw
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
	id, idEdition, _ := v.finalUpload0036(t, x, "ID_BOTH")
	card, cardEdition, _ := v.finalUpload0036(t, x, "BANK_CARD")
	v.finalSave0036(t, x, nil, true)
	require.Equal(t, "VERIFY", v.d.Stage)
	return x, v, finalAssets0036{id: id, idEdition: idEdition, card: card, cardEdition: cardEdition}
}

// TestPER0036ProxyConfirmHTTP 代录保存后正式送审，本人经专用入口确认后才可到岗。
func TestPER0036ProxyConfirmHTTP(t *testing.T) {
	x, v, _ := finalProxySaveFlow0036(t)
	// 代录提交后本人可在专用入口确认，送审前先取本人登录。
	self := x.selfLogin0037(t, v, x.session0037(t, v))
	view := v.selfRead0037(t, self)
	require.Equal(t, "VERIFY", view["stage"])
	verifyAllItems36(t, v)
	v.readDraft0037(t)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	confirm := v.selfAnswerBody0035(t, selfAnswer0035{Action: "CONFIRM", Request: rand.Text()})
	confirmed := self.call(t, "my-entry/answer", confirm, 200)
	require.Equal(t, "CONFIRMED", confirmed["state"])
	v.refresh0037(t)
	require.Equal(t, "APPROVING", v.d.Stage)
	if sent["state"] != "PENDING" {
		t.Fatal("送审未生成独立待办")
	}
}
