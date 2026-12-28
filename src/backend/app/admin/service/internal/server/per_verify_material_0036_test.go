// 核验原件只对当前经办开放，换件或换人后旧凭据立即失效。
package server_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

const verifyPath = "enterprise-personnel-verify/"

// verifyCatalog0036 在 0021 原件目录上追加逐件核验授权，其余项保持不变。
func verifyCatalog0036(items []object) []object {
	items = originalCatalog0015(items)
	fields := object{"name": []string{"read"}, "phone": []string{"read"}, "identity.kind": []string{"read"},
		"identity.number": []string{"read"}, "identity.expiry": []string{"read"},
		"identity.photo": []string{"original"}, "bank.name": []string{"read"}, "bank.number": []string{"read"},
		"bank.holder": []string{"read"}, "bank.photo": []string{"original"},
		"registration": []string{"original"}, "materials": []string{"original"}}
	profile := object{"fields": fields, "states": []string{"VERIFY"}}
	return append(items, object{"id": "per.verify", "resource": "personnel", "action": "verify", "name": "逐件核验",
		"objects": items[0]["objects"], "profile": profile})
}

// prepareVerify36 准备处于核验阶段、已有当前原件的真实入职单，尚未送审。
func prepareVerify36(t *testing.T) (*originals21, object) {
	t.Helper()
	o := realOriginalsWith21(t, approvalAt(t, verifyCatalog0036, "4001"))
	o.verifyGrant = perDirect(t, o.fixture, o.readerID(t), "verify")
	onboardFixture(t, o.approvalEnv)
	draft := o.completeEntry(t, true)
	o.call(t, approvalPath+"publish", approvalRule(t, o.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	o.d = docket0015(t, o.approvalEnv, "entry", "registration")
	o.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	o.photo(t)
	return o, draft
}

// readerID 从合成目录取实际经办账号，只用于追加核验授权。
func (o *originals21) readerID(t *testing.T) any {
	t.Helper()
	return o.db.Client.User.Query().Where(user.Username(o.reader.login["username"].(string))).OnlyIDX(viewer.NewSystemViewerContext(t.Context()))
}

// viewTarget 只给页面可见的三个编号，任务与经办定位均由服务端重建。
func (o *originals21) viewTarget() object {
	return object{"caseId": fmt.Sprint(o.d.CaseID), "assetId": fmt.Sprint(o.file.ID), "edition": fmt.Sprint(o.file.Edition)}
}

// view36 断言正文与合成件一致，并返回查阅键。
func (o *originals21) view36(t *testing.T, q object, want int) string {
	t.Helper()
	body := o.reader.call(t, verifyPath+"material/view", q, want)
	if want != 200 {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(body["content"].(string))
	if err != nil || !bytes.Equal(raw, o.body) || body["mediaType"] != "image/png" || body["extension"] != "png" {
		t.Fatal("核验原件非当前合成件")
	}
	return body["readKey"].(string)
}

// shown36 回传同一件的查阅键。
func (o *originals21) shown36(t *testing.T, q object, key string, want int) {
	t.Helper()
	q["readKey"] = key
	o.reader.call(t, verifyPath+"material/shown", q, want)
}

// TestPER0036VerifyMaterial 核验阶段只有当前经办取得原件，三段记录齐备。
func TestPER0036VerifyMaterial(t *testing.T) {
	o, _ := prepareVerify36(t)
	if o.db.Client.HcmPerDocket.GetX(viewer.NewSystemViewerContext(t.Context()), o.d.ID).Stage != "VERIFY" {
		t.Fatal("核验查看须在核验阶段进行")
	}
	q := o.viewTarget()
	key := o.view36(t, q, 200)
	// 审批人不是核验职责，不能借审批资格取得核验原件。
	o.checker.call(t, verifyPath+"material/view", q, 403)
	verifyMaterialRecords36(t, o, key)
	// 换件后旧件和旧键都不再有效，必须按新件重看。
	verifyMaterialReplacement36(t, o, key)
}

// verifyMaterialRecords36 授权、返回、展示三段齐全且同键只回执一次。
func verifyMaterialRecords36(t *testing.T, o *originals21, key string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	if o.db.Client.HcmPerViewLog.Query().CountX(ctx) != 2 {
		t.Fatal("取得原件后应留下授权和完整返回记录")
	}
	// 未展示前不能签发回执，错误键也不得推进。
	o.shown36(t, o.viewTarget(), "not-a-real-read-key", 409)
	o.shown36(t, o.viewTarget(), key, 200)
	if o.db.Client.HcmPerViewLog.Query().CountX(ctx) != 3 {
		t.Fatal("核验查看须有授权、返回和展示三条记录")
	}
	// 同一查阅键不能重复登记展示。
	o.shown36(t, o.viewTarget(), key, 409)
}

// verifyMaterialReplacement36 换件后旧件与旧键均拒绝，当前经办可重看新件。
func verifyMaterialReplacement36(t *testing.T, o *originals21, key string) {
	t.Helper()
	old := o.viewTarget()
	o.photo(t)
	o.view36(t, old, 403)
	o.shown36(t, o.viewTarget(), key, 409)
	if o.view36(t, o.viewTarget(), 200) == "" {
		t.Fatal("换件后当前经办不能重看")
	}
}

// TestPER0036VerifyMaterialArrival 待到岗阶段只放开证件页给核验职责。
func TestPER0036VerifyMaterialArrival(t *testing.T) {
	o, draft := prepareVerify36(t)
	o.shown36(t, o.viewTarget(), o.view36(t, o.viewTarget(), 200), 200)
	out := approvalConfirm(t, o.reader, approvalAction(draft, "SUBMIT"))
	o.view(t, o.checker, out)
	approvalConfirm(t, o.checker, approvalAction(out, "APPROVE"))
	// 批准后原经办仍是核验职责，可在到岗阶段重看证件页。
	if o.db.Client.HcmPerDocket.GetX(viewer.NewSystemViewerContext(t.Context()), o.d.ID).Stage != "ARRIVAL" {
		t.Fatal("批准后未进入待到岗")
	}
	o.view36(t, o.viewTarget(), 200)
	// 审批人没有核验职责，到岗阶段同样不能取得核验原件。
	o.checker.call(t, verifyPath+"material/view", o.viewTarget(), 403)
}

// TestPER0036VerifyReadRights 同店核验人可以看状态，不能借回读权限取得非本人经办原件。
func TestPER0036VerifyReadRights(t *testing.T) {
	o := prepareItem36(t)
	q := object{"caseId": fmt.Sprint(o.d.CaseID)}
	o.checker.call(t, verifyPath+"read", q, 403)
	id := o.checkerID(t)
	grant := perDirect(t, o.fixture, id, "verify")
	out := o.checker.call(t, verifyPath+"read", q, 200)
	if out["stage"] != "VERIFY" || len(out["items"].([]any)) != 10 {
		t.Fatal("回读缺核验阶段或应核项")
	}
	// 状态回读不得顺带返回原件或正文。
	require.Empty(t, out["values"])
	require.Empty(t, out["originals"])
	o.checker.call(t, verifyPath+"read", object{"caseId": q["caseId"], "purpose": "VERIFY"}, 403)
	o.checker.call(t, verifyPath+"material/view", o.viewTarget(), 403)
	revokeEntry(t, o.fixture, id, grant)
	o.checker.call(t, verifyPath+"read", q, 403)
}

// TestPER0036VerifyArrivalScope 待到岗时同店有核验职责的非经办只能查证件，不能看卡。
func TestPER0036VerifyArrivalScope(t *testing.T) {
	v := fullIntake36(t)
	verifyAllItems36(t, v)
	clearOffer36(t, v)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, v.checker, sent)
	approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	// 批准后按原单核对同一人的证件与卡照权限。
	var form data.FormContent
	ensure(t, json.Unmarshal(v.d.Form, &form))
	id := v.checkerID(t)
	grant := perDirect(t, v.fixture, id, "verify")
	q := v.viewTarget()
	v.checker.call(t, verifyPath+"material/view", q, 200)
	q["assetId"], q["edition"] = fmt.Sprint(form.Card.ID), fmt.Sprint(form.Card.Edition)
	v.checker.call(t, verifyPath+"material/view", q, 403)
	revokeEntry(t, v.fixture, id, grant)
	v.checker.call(t, verifyPath+"material/view", v.viewTarget(), 403)
}
