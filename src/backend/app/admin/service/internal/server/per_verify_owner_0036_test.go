// 经办重派须重新核验，旧代结论只作历史留存。
package server_test

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
)

// TestPER0036VerifyOwnerEpoch 换代后先拒绝送审，同代资料经重新核验后放行。
func TestPER0036VerifyOwnerEpoch(t *testing.T) {
	v := fullIntake36(t)
	verifyAllItems36(t, v)
	clearOffer36(t, v)
	db := v.db.Client
	q := approvalAction(v.draft, "SUBMIT")
	v.reader.call(t, approvalPath+"preview", q, 200)
	// 仅经办代次变化，照片和表单内容未变。
	v.d = db.HcmPerDocket.UpdateOneID(v.d.ID).AddOwnerEpoch(1).AddVersion(1).SaveX(v.ctx)
	v.reader.call(t, approvalPath+"preview", q, 409)
	ensureOffer36(t, v.originals21)
	verifyAllItems36(t, v)
	clearOffer36(t, v)
	v.reader.call(t, approvalPath+"preview", q, 200)
	// 每项原决定均保留为作废行。
	if db.HcmPerReview.Query().Where(hcmperreview.State("INVALID")).CountX(v.ctx) != 10 {
		t.Fatal("旧经办的结论未完整保留")
	}
}

// TestPER0036VerifyOwnerStamp 单独一项缺少本代经办依据也不能送审。
func TestPER0036VerifyOwnerStamp(t *testing.T) {
	v := fullIntake36(t)
	verifyAllItems36(t, v)
	clearOffer36(t, v)
	v.db.Client.HcmPerReview.Update().Where(hcmperreview.ObjectKey("phone")).ClearSetDigest().ExecX(v.ctx)
	v.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
}

// TestPER0036VerifyOwnerLegacy 旧格式登记有人工照片结论时同样不能沿用旧经办。
func TestPER0036VerifyOwnerLegacy(t *testing.T) {
	v := fullIntake36(t)
	verifyPhotoFields36(t, v)
	// 将实际核验结果映射到既有七项旧格式，保留来源和经办印记。
	for _, spec := range photoSpec36 {
		v.db.Client.HcmPerReview.Update().Where(hcmperreview.ObjectKey(spec.item)).SetObjectKey(string(spec.field)).SetState("PASS").SetVerdict("MATCH").ExecX(v.ctx)
	}
	// 老单没有受控安排、上传目录与逐项对照表。
	var raw map[string]json.RawMessage
	ensure(t, json.Unmarshal(v.d.Form, &raw))
	for _, k := range []string{"offer", "comparisons", "pictures"} {
		delete(raw, k)
	}
	body, err := json.Marshal(raw)
	ensure(t, err)
	v.d = v.db.Client.HcmPerDocket.UpdateOneID(v.d.ID).SetForm(body).SaveX(v.ctx)
	q := approvalAction(v.draft, "SUBMIT")
	v.reader.call(t, approvalPath+"preview", q, 200)
	v.db.Client.HcmPerDocket.UpdateOneID(v.d.ID).AddOwnerEpoch(1).ExecX(v.ctx)
	v.reader.call(t, approvalPath+"preview", q, 409)
}

// TestPER0036VerifyOwnerArrival 已批准的原件不因接手重新要求核验。
func TestPER0036VerifyOwnerArrival(t *testing.T) {
	v := fullIntake36(t)
	verifyAllItems36(t, v)
	clearOffer36(t, v)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, v.checker, sent)
	approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	db := v.db.Client
	d := db.HcmPerDocket.UpdateOneID(v.d.ID).AddOwnerEpoch(1).SaveX(v.ctx)
	q := data.EntryReviews{Store: v.store, Tenant: d.TenantID, Book: d.BookID, Complete: map[int64]bool{d.RevisionID: true}}
	// 批准后的接手不会再走送审入口，直接复核同一原件门槛。
	ensure(t, roles.AttemptTransaction(v.ctx, db, func(tx *ent.Tx) error { return q.Require(v.ctx, tx) }).Err)
	if d.Stage != "ARRIVAL" || !q.Complete[d.RevisionID] {
		t.Fatal("批准后接手不应重开核验")
	}
}

// TestPER0036VerifyModernOnly 新格式即使其余九项齐全也不能用旧键凑齐，失去有效期选择同样拒绝。
func TestPER0036VerifyModernOnly(t *testing.T) {
	v := fullIntake36(t)
	verifyAllItems36(t, v)
	clearOffer36(t, v)
	q := approvalAction(v.draft, "SUBMIT")
	db := v.db.Client
	name := db.HcmPerReview.Query().Where(hcmperreview.ObjectKey("name")).OnlyIDX(v.ctx)
	db.HcmPerReview.UpdateOneID(name).SetObjectKey("ID_NAME").ExecX(v.ctx)
	v.reader.call(t, approvalPath+"preview", q, 409)
	db.HcmPerReview.UpdateOneID(name).SetObjectKey("name").ExecX(v.ctx)
	// 旧记录缺有效期选择，不允许沿用。
	db.HcmPerReview.Update().Where(hcmperreview.ObjectKey("identity.expiry")).ClearPhotoState().ExecX(v.ctx)
	v.reader.call(t, approvalPath+"preview", q, 409)
}
