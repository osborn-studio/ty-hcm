// 登记表和其他材料沿同一核验入口查看原件并进入正式闸门，无原件时留密封依据。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// allowMaterials36 为填表阶段补上登记表和其他材料的可写栏位。
func allowMaterials36(t *testing.T, v *intake0035) {
	t.Helper()
	fields := []string{"name", "phone", "identity.kind", "identity.number", "identity.photo",
		"bank.name", "bank.holder", "bank.number", "bank.photo", "registration", "materials"}
	raw, err := json.Marshal(fields)
	ensure(t, err)
	ctx := viewer.NewSystemViewerContext(t.Context())
	v.d = v.db.Client.HcmPerDocket.UpdateOneID(v.d.ID).SetAllowedFields(raw).AddVersion(1).SaveX(ctx)
	v.self.Page.Version = v.d.Version
}

// materialIntake36 在归单前上传登记表和材料原件，保留标准照片并完成送审捕获。
func materialIntake36(t *testing.T) (*intake0035, per.Original, per.Original) {
	t.Helper()
	v := start0035(t)
	// 混合附件正例的本店经办还须明确取得本步工资查看权。
	attachmentGrant36(t, v, "")
	allowMaterials36(t, v)
	// 两类原件按普通受控上传归单，字段引用指向当前附件。
	reg := v.attach0035(t, "ENTRY_FORM", 1)
	mat := v.attach0035(t, "OTHER", 1)
	ensure(t, v.capture0035(v.form0035(t)))
	addOfferMaterial36(t, v)
	checkMaterialFields36(t, v, reg, mat)
	return v, reg, mat
}

// addOfferMaterial36 补齐正式送审所需的核准安排引用并收回本人写集合。
func addOfferMaterial36(t *testing.T, v *intake0035) {
	t.Helper()
	var raw map[string]any
	ensure(t, json.Unmarshal(v.d.Form, &raw))
	raw["offer"] = "41"
	body, err := json.Marshal(raw)
	ensure(t, err)
	ctx := viewer.NewSystemViewerContext(t.Context())
	v.d = v.db.Client.HcmPerDocket.UpdateOneID(v.d.ID).SetForm(body).SetAllowedFields([]byte("[]")).AddVersion(1).SaveX(ctx)
}

// checkMaterialFields36 当前表单只引用本次两件原件，代次与上传版本一致。
func checkMaterialFields36(t *testing.T, v *intake0035, reg, mat per.Original) {
	t.Helper()
	var form data.FormContent
	ensure(t, json.Unmarshal(v.d.Form, &form))
	// 字段引用原件编号，而不是普通文本密文编号。
	for key, file := range map[string]per.Original{"registration": reg, "materials": mat} {
		value := form.Fields[key]
		if value.Ref != file.ID || value.Edition != file.Edition {
			t.Fatalf("材料字段未引用当前原件 %s=%v", key, value)
		}
	}
}

// TestPER0036VerifyEntryMaterials 登记表和材料必须打开原件后才可通过并进入闸门。
func TestPER0036VerifyEntryMaterials(t *testing.T) {
	v, reg, mat := materialIntake36(t)
	// 未查看原件时不能直接通过材料项。
	missing := itemRequest36(itemTarget36(t, v.originals21), "registration", 1)
	v.reader.call(t, verifyPath+"item/verify", missing, 400)
	verifyAllItems36(t, v)
	verifyMaterialItem36(t, v, "registration", reg)
	verifyMaterialItem36(t, v, "materials", mat)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if v.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(v.d.RevisionID), hcmperreview.State("PASSED")).CountX(ctx) != 12 {
		t.Fatal("登记表和材料未纳入逐项核验")
	}
	// 全部包括两项材料通过后正式送审闸门才放行。
	clearOffer36(t, v)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, v.checker, sent)
	approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
}

// verifyMaterialItem36 查看材料原件并确认展示后按当前代次逐项通过。
func verifyMaterialItem36(t *testing.T, v *intake0035, item string, file per.Original) {
	t.Helper()
	// 核验阶段查看登记表或材料原件必须返回实际内容。
	itemView36{t: t, v: v, item: item, generation: 1, asset: file.ID, edition: file.Edition}.run()
}

// addNoteFields36 为已有核验单补充没有原件的登记表和材料字段。
func addNoteFields36(t *testing.T, o *originals21) {
	t.Helper()
	var raw map[string]any
	ensure(t, json.Unmarshal(o.d.Form, &raw))
	// 只保留引用编号和版次，不构造任何原件资产。
	raw["fields"] = map[string]any{
		"registration": map[string]any{"ref": "9101", "edition": "1"},
		"materials":    map[string]any{"ref": "9102", "edition": "1"},
	}
	body, err := json.Marshal(raw)
	ensure(t, err)
	ctx := viewer.NewSystemViewerContext(t.Context())
	o.d = o.db.Client.HcmPerDocket.UpdateOneID(o.d.ID).SetForm(body).AddVersion(1).SaveX(ctx)
}

// TestPER0036VerifyMaterialNote 没有照片的材料项必须像电话核实一样写明依据。
func TestPER0036VerifyMaterialNote(t *testing.T) {
	o := prepareItem36(t)
	addNoteFields36(t, o)
	for _, item := range []string{"registration", "materials"} {
		// 缺说明不能把无原件材料项直接通过。
		blank := itemRequest36(itemTarget36(t, o), item, 1)
		o.reader.call(t, verifyPath+"item/verify", blank, 400)
		// 写明依据后按本次核验命令密封留证。
		q := itemRequest36(itemTarget36(t, o), item, 1)
		q["explanation"] = "已对照原件核实，资料完整"
		o.reader.call(t, verifyPath+"item/verify", q, 200)
		checkNoteRow36(t, o, item)
	}
}

// checkNoteRow36 无原件材料结论只有密封说明，不带查看记录或照片来源。
func checkNoteRow36(t *testing.T, o *originals21, item string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := o.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(o.d.RevisionID), hcmperreview.ObjectKey(item)).OnlyX(ctx)
	if row.State != "PASSED" || row.SourceKey != nil || row.ReasonRef == nil || row.ProofID != nil {
		t.Fatalf("无原件材料项未留密封依据 %s=%v", item, fmt.Sprint(row))
	}
	// 依据必须按本次核验命令密封，不能借用其他命令。
	note := o.db.Client.HcmPerSecret.GetX(ctx, *row.ReasonRef)
	if note.Item != "REASON" || note.CommandID == nil || *note.CommandID != row.CommandID {
		t.Fatal("无原件材料说明未按本次核验命令密封")
	}
}

// TestPER0036VerifyStaleMaterial 登记表原件字段与归单件不一致时，不能改走说明通道。
func TestPER0036VerifyStaleMaterial(t *testing.T) {
	v, reg, mat := materialIntake36(t)
	// 其他材料不能冒充登记表本件已看。
	req := itemRequest36(itemTarget36(t, v.originals21), "registration", 1)
	req["readKey"] = viewKeyForAsset36(t, v.originals21, mat.ID, mat.Edition)
	v.reader.call(t, verifyPath+"item/verify", req, 409)
	var f data.FormContent
	ensure(t, json.Unmarshal(v.d.Form, &f))
	f.Fields["registration"] = data.FormValue{Ref: reg.ID, Edition: 2, Source: "SELF"}
	raw, err := json.Marshal(f)
	ensure(t, err)
	v.d = v.db.Client.HcmPerDocket.UpdateOneID(v.d.ID).SetForm(raw).AddVersion(1).SaveX(v.ctx)
	// 登记表仍有原件，不能用新版本的文字说明代替查看。
	req = itemRequest36(itemTarget36(t, v.originals21), "registration", 2)
	req["explanation"] = "已核对合成登记表"
	v.reader.call(t, verifyPath+"item/verify", req, 400)
	if v.db.Client.HcmPerReview.Query().ExistX(v.ctx) {
		t.Fatal("错版材料仍能写入核验")
	}
}

// TestPER0036VerifyMaterialReplaced 送审重查两件材料在核验后是否已被替换。
func TestPER0036VerifyMaterialReplaced(t *testing.T) {
	v, reg, mat := materialIntake36(t)
	verifyAllItems36(t, v)
	verifyMaterialItem36(t, v, "registration", reg)
	verifyMaterialItem36(t, v, "materials", mat)
	clearOffer36(t, v)
	q := approvalAction(v.draft, "SUBMIT")
	v.reader.call(t, approvalPath+"preview", q, 200)
	v.db.Client.HcmPerAsset.UpdateOneID(mat.ID).SetSupersededAt(time.Now()).AddVersion(1).ExecX(v.ctx)
	v.reader.call(t, approvalPath+"preview", q, 409)
}
