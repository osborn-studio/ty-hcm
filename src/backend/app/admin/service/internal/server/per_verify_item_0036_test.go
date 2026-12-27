// 逐项核验经 HTTP 使用本次展示记录或密封说明，旧版和异人均不能借用。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// prepareItem36 在真实核验单上补齐可解码的表单字段和照片依据。
func prepareItem36(t *testing.T) *originals21 {
	t.Helper()
	o, _ := prepareVerify36(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), o.db.Client
	day := time.Date(2028, 2, 24, 0, 0, 0, 0, time.UTC)
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		cur := tx.HcmPerDocket.GetX(ctx, o.d.ID)
		f := issueInput(t, o.approvalEnv, tx.HcmRevision.GetX(ctx, cur.RevisionID))
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		var raw map[string]any
		ensure(t, jsonUnmarshal36(cur.Form, &raw))
		name := data.Comparison{Asset: o.file.ID, Generation: 1, Value: data.SecretLink{ID: 9001, Tenant: 1, UID: "name-36", Item: "NAME"}, Scope: "scope-name"}
		idn := data.Comparison{Asset: o.file.ID, Generation: 1, Value: data.SecretLink{ID: 9002, Tenant: 1, UID: "id-36", Item: "ID"}, Scope: "scope-id"}
		raw["offer"] = "41"
		raw["revision"] = cur.RevisionID
		raw["comparisons"] = map[per.PhotoField]data.Comparison{
			per.IDName: name, per.IDType: {Asset: o.file.ID, Generation: 1}, per.IDNumber: idn,
			per.IDExpiry: {Asset: o.file.ID, Generation: 1},
		}
		raw["fields"] = map[string]data.FormValue{
			"name": {Ref: 9001, Edition: 1, Source: "SELF"}, "phone": {Ref: 9004, Edition: 1, Source: "SELF"},
			"identity.kind": {Ref: 9005, Edition: 1}, "identity.number": {Ref: 9002, Edition: 1},
			"identity.expiry": {Ref: 9006, Edition: 1}, "identity.photo": {Ref: o.file.Secret, Edition: 1},
			"bank.name": {Ref: 9003, Edition: 1}, "bank.number": {Ref: 9003, Edition: 1},
			"bank.holder": {Ref: 9001, Edition: 1}, "bank.photo": {Ref: 9003, Edition: 1},
		}
		body, err := marshal36(raw)
		if err != nil {
			return err
		}
		o.d = tx.HcmPerDocket.UpdateOneID(cur.ID).SetForm(body).SetEffectiveOn(day).AddVersion(1).SaveX(ctx)
		// 逐项核验与本人入口共用原单，补上当前账号绑定和已核登记。
		binding := tx.HcmPersonBinding.GetX(ctx, o.d.OwnerBindingID)
		reg := tx.HcmPerRegistration.Create().SetTenantID(o.d.TenantID).SetRegKey("reg-" + o.d.SubjectKey).
			SetSubjectKey(o.d.SubjectKey).SetCompanyKey(o.d.CompanyKey).SetIssueBookID(o.d.BookID).
			SetIssuerMember(o.d.OwnerMember).SetScopeDigest(strings.Repeat("c", 64)).SetBodyDigest(strings.Repeat("d", 64)).
			SetVerifiedRef("verified-36").SetCaseID(o.d.CaseID).SetState("VERIFIED").SaveX(ctx)
		tx.HcmPerEntryAccess.Create().SetTenantID(o.d.TenantID).SetBookID(o.d.BookID).SetCaseID(o.d.CaseID).
			SetRegistrationID(reg.ID).SetUserID(binding.UserID).SetMemberID(o.d.OwnerMember).SetEpoch(1).
			SetDedicated(false).SetState("READ_ONLY").SaveX(ctx)
		return nil
	}).Err)
	o.d = db.HcmPerDocket.GetX(ctx, o.d.ID)
	return o
}

// itemTarget36 当前办理稿的页面版本。
func itemTarget36(t *testing.T, o *originals21) object {
	t.Helper()
	d := o.db.Client.HcmPerDocket.GetX(viewer.NewSystemViewerContext(t.Context()), o.d.ID)
	return object{"caseId": fmt.Sprint(d.CaseID), "revisionId": fmt.Sprint(d.RevisionID), "version": fmt.Sprint(d.Version), "fillEpoch": fmt.Sprint(d.FillEpoch)}
}

// itemRequest36 组装逐项核验请求，默认通过并已人工核对。
func itemRequest36(target object, item string, generation int32) object {
	return object{"target": target, "requestId": rand.Text(), "item": item, "generation": generation, "pass": true, "verified": true}
}

// viewKey36 取得当前证件原件的核验查阅键并确认已展示。
func viewKey36(t *testing.T, o *originals21) string {
	t.Helper()
	key := o.view36(t, o.viewTarget(), 200)
	o.shown36(t, o.viewTarget(), key, 200)
	return key
}

// TestPER0036ViewProofLookup 同一事务按当前原单、用户、绑定和原件版本回查展示凭据。
func TestPER0036ViewProofLookup(t *testing.T) {
	o := prepareItem36(t)
	key := viewKey36(t, o)
	ctx := viewer.NewSystemViewerContext(t.Context())
	d := o.db.Client.HcmPerDocket.GetX(ctx, o.d.ID)
	binding := o.db.Client.HcmPersonBinding.GetX(ctx, d.OwnerBindingID)
	tx, err := o.db.Client.Tx(ctx)
	ensure(t, err)
	q := data.EntryViewProofQuery{Docket: d, User: binding.UserID, Binding: binding.ID, Asset: o.file.ID, Edition: o.file.Edition, Key: key}
	if id, err := data.ReadEntryViewProof(ctx, tx, q); err != nil || id <= 0 {
		t.Fatal("当前展示凭据未回查成功", err)
	}
	q.Key = "not-a-real-read-key"
	if _, err := data.ReadEntryViewProof(ctx, tx, q); err == nil {
		t.Fatal("错误查阅键通过回查")
	}
	q.Key = key
	ensure(t, tx.Rollback())
	// 换图后旧件不再属于当前表单，旧凭据立即失效。
	o.photo(t)
	d = o.db.Client.HcmPerDocket.GetX(ctx, o.d.ID)
	tx, err = o.db.Client.Tx(ctx)
	ensure(t, err)
	defer func() { ensure(t, tx.Rollback()) }()
	if _, err := data.ReadEntryViewProof(ctx, tx, q); err == nil {
		t.Fatal("换件后旧凭据仍可回查")
	}
}

// TestPER0036VerifyItemHTTP 照片派生项凭本次展示记录通过，重放不再写入。
func TestPER0036VerifyItemHTTP(t *testing.T) {
	o := prepareItem36(t)
	key := viewKey36(t, o)
	q := itemRequest36(itemTarget36(t, o), "name", 1)
	q["readKey"] = key
	got := o.reader.call(t, verifyPath+"item/verify", q, 200)
	// 重放同一请求回读原受理，不产生第二条结论。
	again := o.reader.call(t, verifyPath+"item/verify", q, 200)
	if again["target"] == nil || got["target"] == nil || fmt.Sprint(again["target"]) != fmt.Sprint(got["target"]) {
		t.Fatal("重放未返回原受理版本")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := o.db.Client.HcmPerReview.Query().OnlyX(ctx)
	if rows.State != "PASSED" || rows.Verdict == nil || *rows.Verdict != "CONFIRMED" || rows.SourceKey == nil ||
		*rows.SourceKey != fmt.Sprintf("ASSET/%d/%d", o.file.ID, o.file.Edition) || rows.CommandID <= 0 || rows.ProofID != nil {
		t.Fatalf("逐项通过记录缺少本次来源或凭据 state=%s verdict=%v source=%v want=%s cmd=%d proof=%v", rows.State, value36(rows.Verdict), value36(rows.SourceKey), fmt.Sprintf("ASSET/%d/%d", o.file.ID, o.file.Edition), rows.CommandID, rows.ProofID)
	}
	// 同号不同载荷必须拒绝，不能覆盖原结论。
	q["item"] = "identity.number"
	o.reader.call(t, verifyPath+"item/verify", q, 409)
	// 旧查阅键在版本变化后不能用于另一项。
	next := itemRequest36(itemTarget36(t, o), "identity.number", 1)
	next["readKey"] = key
	o.reader.call(t, verifyPath+"item/verify", next, 409)
}

// TestPER0036VerifyItemReturn 退回必须逐项留因，并把本人待补交项交回。
func TestPER0036VerifyItemReturn(t *testing.T) {
	o := prepareItem36(t)
	key := viewKey36(t, o)
	q := itemRequest36(itemTarget36(t, o), "name", 1)
	delete(q, "pass")
	delete(q, "verified")
	q["readKey"], q["explanation"] = key, "请补正姓名"
	o.reader.call(t, verifyPath+"item/verify", q, 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := o.db.Client.HcmPerReview.Query().OnlyX(ctx)
	if row.State != "RETURNED" || row.ReasonRef == nil || *row.ReasonRef <= 0 {
		t.Fatal("退回缺少密封说明或状态")
	}
	d := o.db.Client.HcmPerDocket.GetX(ctx, o.d.ID)
	if d.Stage != "SUPPLEMENT" || d.FillEpoch != o.d.FillEpoch+1 {
		t.Fatal("退回未转本项补交", d.Stage, d.FillEpoch, o.d.FillEpoch)
	}
	// 缺少说明的核验不能落库。
	o2 := prepareItem36(t)
	q = itemRequest36(itemTarget36(t, o2), "phone", 1)
	delete(q, "pass")
	delete(q, "verified")
	o2.reader.call(t, verifyPath+"item/verify", q, 400)
}

// TestPER0036VerifyItemPhone 手机号只认本命令密封的电话核实说明。
func TestPER0036VerifyItemPhone(t *testing.T) {
	o := prepareItem36(t)
	q := itemRequest36(itemTarget36(t, o), "phone", 1)
	q["explanation"] = "已电话核实本人"
	o.reader.call(t, verifyPath+"item/verify", q, 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := o.db.Client.HcmPerReview.Query().OnlyX(ctx)
	if row.State != "PASSED" || row.ProofID != nil || row.ReasonRef == nil {
		t.Fatal("手机核验未保存密封说明凭据")
	}
	note := o.db.Client.HcmPerSecret.GetX(ctx, *row.ReasonRef)
	if note.Item != "REASON" || note.CommandID == nil || *note.CommandID != row.CommandID || note.Cipher == nil {
		t.Fatal("电话说明未按本次核验命令密封")
	}
	// 缺说明或带查阅键都不能冒充手机核实。
	next := itemRequest36(itemTarget36(t, o), "phone", 1)
	o.reader.call(t, verifyPath+"item/verify", next, 400)
	next = itemRequest36(itemTarget36(t, o), "phone", 1)
	next["explanation"], next["readKey"] = "已电话核实本人", "not-a-real-read-key"
	o.reader.call(t, verifyPath+"item/verify", next, 400)
}

// TestPER0036VerifyItemRights 非当前经办即使有核验职责也不能逐项核验。
func TestPER0036VerifyItemRights(t *testing.T) {
	o := prepareItem36(t)
	key := viewKey36(t, o)
	// 独立审批人没有核验职责。
	q := itemRequest36(itemTarget36(t, o), "name", 1)
	q["readKey"] = key
	o.checker.call(t, verifyPath+"item/verify", q, 403)
	// 同店另一人有核验职责也不是本单当前经办。
	perDirect(t, o.fixture, o.checkerID(t), "verify")
	o.checker.call(t, verifyPath+"item/verify", itemRequest36(itemTarget36(t, o), "name", 1), 403)
}

// hcmperreview_revision 仅用于统计本修订当前结论。
func hcmperreview_revision(id int64) predicate.HcmPerReview {
	return hcmperreview.RevisionID(id)
}

// hcmperreview_state 统计指定当前结论状态。
func hcmperreview_state(state string) predicate.HcmPerReview { return hcmperreview.State(state) }

// value36 只用于失败断言显示可空文本。
func value36(v *string) string {
	if v == nil {
		return "<nil>"
	}
	return *v
}

// jsonUnmarshal36 与 marshal36 保持合成表单往返不丢键。
func jsonUnmarshal36(raw []byte, out any) error { return json.Unmarshal(raw, out) }

func marshal36(in any) ([]byte, error) { return json.Marshal(in) }

// checkerID 当前合成审批人的账号编号。
func (o *originals21) checkerID(t *testing.T) any {
	t.Helper()
	return o.db.Client.User.Query().Where(user.Username(o.checker.login["username"].(string))).OnlyIDX(viewer.NewSystemViewerContext(t.Context()))
}

// verifyAllItems36 用真实 HTTP 逐项查看并核验本单全部照片、证件、卡照和电话项。
func verifyAllItems36(t *testing.T, v *intake0035) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), v.db.Client
	day := v.d.EffectiveOn.Format(time.DateOnly)
	// 七项照片对照字段按当前比对代次逐项取原件和凭据。
	for _, spec := range []struct {
		field per.PhotoField
		item  string
	}{
		{per.IDName, "name"}, {per.IDType, "identity.kind"}, {per.IDNumber, "identity.number"},
		{per.IDExpiry, "identity.expiry"}, {per.CardBank, "bank.name"}, {per.CardNumber, "bank.number"}, {per.CardHolder, "bank.holder"},
	} {
		j, err := data.CurrentPhoto(v.d, spec.field, day, "MANUAL")
		ensure(t, err)
		verifyOneItem36(t, v, spec.item, int32(j.Generation), j.Asset, j.Edition)
	}
	// 整张证件与卡照原件各核一次；多面证件按当前原件的首个文件回查。
	var content data.FormContent
	ensure(t, json.Unmarshal(v.d.Form, &content))
	verifyOneItem36(t, v, "identity.photo", 1, content.Originals.Files[0].ID, content.Originals.Files[0].Edition)
	verifyOneItem36(t, v, "bank.photo", 1, content.Card.ID, content.Card.Edition)
	// 手机号只留密封电话核实说明。
	q := itemRequest36(itemTarget36(t, v.originals21), "phone", 1)
	q["explanation"] = "已电话核实本人"
	v.reader.call(t, verifyPath+"item/verify", q, 200)
	v.d = db.HcmPerDocket.GetX(ctx, v.d.ID)
}

// verifyOneItem36 查看指定原件、确认展示并逐项通过。
func verifyOneItem36(t *testing.T, v *intake0035, item string, generation int32, asset, edition int64) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), v.db.Client
	t.Logf("verify item=%s gen=%d asset=%d edition=%d", item, generation, asset, edition)
	target := object{"caseId": fmt.Sprint(v.d.CaseID), "assetId": fmt.Sprint(asset), "edition": fmt.Sprint(edition)}
	view := v.reader.call(t, verifyPath+"material/view", target, 200)
	key := view["readKey"].(string)
	shown := object{"caseId": fmt.Sprint(v.d.CaseID), "assetId": fmt.Sprint(asset), "edition": fmt.Sprint(edition), "readKey": key}
	v.reader.call(t, verifyPath+"material/shown", shown, 200)
	q := itemRequest36(itemTarget36(t, v.originals21), item, generation)
	q["readKey"] = key
	v.reader.call(t, verifyPath+"item/verify", q, 200)
	v.d = db.HcmPerDocket.GetX(ctx, v.d.ID)
}

// TestPER0036VerifyAllSubmit 新入口逐项核验全部项目后，正式送审闸门才放行。
func TestPER0036VerifyAllSubmit(t *testing.T) {
	v := start0035(t)
	q := v.form0035(t)
	ensure(t, v.capture0035(q))
	// 正式提交后原单不再保留本人可写集合，并保留核准安排引用。
	var raw map[string]any
	ensure(t, json.Unmarshal(v.d.Form, &raw))
	raw["offer"] = "41"
	body, err := json.Marshal(raw)
	ensure(t, err)
	v.d = v.db.Client.HcmPerDocket.UpdateOneID(v.d.ID).SetForm(body).SetAllowedFields([]byte("[]")).AddVersion(1).SaveX(viewer.NewSystemViewerContext(t.Context()))
	verifyAllItems36(t, v)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), v.db.Client
	if db.HcmPerReview.Query().Where(hcmperreview_revision(v.d.RevisionID), hcmperreview_state("PASSED")).CountX(ctx) != 10 {
		t.Fatal("逐项核验未覆盖全部必核项")
	}
	// 旧批准夹具没有可读安排密文，移除测试注入的占位安排后走原送审路径。
	raw = map[string]any{}
	ensure(t, json.Unmarshal(v.d.Form, &raw))
	delete(raw, "offer")
	body, err = json.Marshal(raw)
	ensure(t, err)
	v.d = db.HcmPerDocket.UpdateOneID(v.d.ID).SetForm(body).AddVersion(1).SaveX(ctx)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, v.checker, sent)
	approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
}

// TestPER0036VerifyItemManual 识别或页面勾选不能代替人工核实，他人卡不能通过。
func TestPER0036VerifyItemManual(t *testing.T) {
	o := prepareItem36(t)
	key := viewKey36(t, o)
	// 未勾人工核实不能通过。
	q := itemRequest36(itemTarget36(t, o), "name", 1)
	delete(q, "verified")
	q["readKey"] = key
	o.reader.call(t, verifyPath+"item/verify", q, 400)
	// 明确他人卡即使有说明也只能退回。
	q = itemRequest36(itemTarget36(t, o), "bank.holder", 1)
	q["readKey"], q["otherOwner"], q["explanation"] = key, true, "已核为他人卡"
	o.reader.call(t, verifyPath+"item/verify", q, 400)
}
