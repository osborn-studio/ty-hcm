// 让本人实际上传、填写、经办人工核实、审批原件展示及预留沿用同一修订。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
)

// reviewCatalog0037 经办人获准核准证件及银行卡，审批人始终只获证件原件。
func reviewCatalog0037(items []object) []object {
	rows := grantOriginal0015(fieldCatalog13(items))
	for _, row := range rows {
		if row["action"] == "verify" {
			fields := row["profile"].(object)["fields"].(object)
			fields["bank.photo"] = []string{"original"}
			for _, key := range []string{"phone", "identity.expiry", "bank.name", "bank.holder", "bank.number"} {
				fields[key] = []string{"read"}
			}
			fields["registration"] = []string{"original"}
			fields["materials"] = []string{"original"}
		}
	}
	return rows
}

// intakeEnv0037 本次不注入 0015 核看替身。岗位及工号仍按实际受理设置。
func intakeEnv0037(t *testing.T) (*approvalEnv, object) {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	a := approvalChecker(t, entryAt(t, personnelFixture(t, reviewCatalog0037), "4001", "upload", "withdraw", "verify"))
	installSeat0032(t, a.fixture)
	onboardFixture(t, a)
	draft := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	a.prepare0037(t)
	return a, draft
}

// verifyField0037 照片项须查看当前原件并确认展示后按本项代次通过。
func (v *intake0035) verifyField0037(t *testing.T, field per.PhotoField) {
	t.Helper()
	j, err := data.CurrentPhoto(v.d, field, v.d.EffectiveOn.Format(time.DateOnly), "MANUAL")
	ensure(t, err)
	// 每一项只提交当前照片版本对应的核验项目键。
	itemView36{t: t, v: v, item: verifyItemKey37(field), generation: int32(j.Generation), asset: j.Asset, edition: j.Edition,
		explanation: "已人工核查合成原件", ownerConfirmed: field == per.CardHolder}.run()
}

// verifyItemKey37 将照片字段映射到逐项核验项目键。
func verifyItemKey37(field per.PhotoField) string {
	switch field {
	case per.IDName:
		return "name"
	case per.IDType:
		return "identity.kind"
	case per.IDNumber:
		return "identity.number"
	case per.IDExpiry:
		return "identity.expiry"
	case per.CardBank:
		return "bank.name"
	case per.CardNumber:
		return "bank.number"
	case per.CardHolder:
		return "bank.holder"
	}
	return ""
}

// verifyRest0037 补齐整件证件、整张卡照和电话核实，满足同一送审闸门。
func (v *intake0035) verifyRest0037(t *testing.T) {
	t.Helper()
	var form data.FormContent
	ensure(t, json.Unmarshal(v.d.Form, &form))
	for _, file := range form.Originals.Files {
		itemView36{t: t, v: v, item: "identity.photo", generation: 1, asset: file.ID, edition: file.Edition, explanation: "已人工核查合成原件"}.run()
		break
	}
	if form.Card.ID > 0 {
		itemView36{t: t, v: v, item: "bank.photo", generation: 1, asset: form.Card.ID, edition: form.Card.Edition, explanation: "已人工核查合成原件"}.run()
	}
	verifyPhone0037(t, v)
}

// verifyPhone0037 电话项只提交密封核实说明。
func verifyPhone0037(t *testing.T, v *intake0035) {
	t.Helper()
	withVerifyForm36(t, v.originals21, func() {
		req := itemRequest36(itemTarget36(t, v.originals21), "phone", 1)
		req["explanation"] = "已电话核实本人"
		v.reader.call(t, verifyPath+"item/verify", req, 200)
	})
}

// verifyAllEntries37 按新入口逐项核验全部必核项。
func (v *intake0035) verifyAllEntries37(t *testing.T) {
	t.Helper()
	// 七项照片对照按当前版本核实，再补整件原件和电话。
	for _, field := range []per.PhotoField{per.IDType, per.IDName, per.IDNumber, per.IDExpiry, per.CardNumber, per.CardBank, per.CardHolder} {
		v.verifyField0037(t, field)
	}
	v.verifyRest0037(t)
}

// TestPER0037ReviewRequestKey 逐项核验必须有请求标识，同号重试回读原受理。
func TestPER0037ReviewRequestKey(t *testing.T) {
	v := start0035(t)
	ensure(t, v.capture0035(v.form0035(t)))
	j, err := data.CurrentPhoto(v.d, per.IDType, v.d.EffectiveOn.Format(time.DateOnly), "MANUAL")
	ensure(t, err)
	withVerifyForm36(t, v.originals21, func() {
		key := viewKeyForAsset36(t, v.originals21, j.Asset, j.Edition)
		req := itemRequest36(itemTarget36(t, v.originals21), "identity.kind", int32(j.Generation))
		req["readKey"], req["explanation"] = key, "已人工核查合成原件"
		// 空请求标识不能冒充一次正式核对。
		delete(req, "requestId")
		v.reader.call(t, verifyPath+"item/verify", req, 400)
		req["requestId"] = "review-id-type-" + rand.Text()[:8]
		v.reader.call(t, verifyPath+"item/verify", req, 200)
		before := v.db.Client.HcmPerReview.Query().OnlyX(v.ctx)
		// 同号同载荷重试只回读原受理，不新增核验记录。
		v.reader.call(t, verifyPath+"item/verify", req, 200)
		replay := v.db.Client.HcmPerReview.Query().OnlyX(v.ctx)
		require.Equal(t, before.CommandID, replay.CommandID)
	})
}

// currentPhoto0037 只从当前生效资料版本取本次识别任务。
func (v *intake0035) currentPhoto0037(t *testing.T, field per.PhotoField) per.PhotoRequest {
	t.Helper()
	j, err := data.CurrentPhoto(v.d, field, v.d.EffectiveOn.Format(time.DateOnly), "MANUAL")
	ensure(t, err)
	return j
}

// submitted0037 核实前和少一项均不得送审。
func (v *intake0035) submitted0037(t *testing.T) object {
	t.Helper()
	q := approvalAction(v.draft, "SUBMIT")
	v.reader.call(t, approvalPath+"preview", q, 409)
	for _, field := range []per.PhotoField{per.IDType, per.IDName, per.IDNumber, per.IDExpiry, per.CardNumber, per.CardBank} {
		v.verifyField0037(t, field)
	}
	v.reader.call(t, approvalPath+"preview", q, 409)
	v.verifyField0037(t, per.CardHolder)
	v.verifyRest0037(t)
	return approvalConfirm(t, v.reader, q)
}

// TestPER0037VerifiedMaterials 本版七项核实齐备才送审，核实记录和下载均不能替代审批人本次展示。
func TestPER0037VerifiedMaterials(t *testing.T) {
	v := start0035(t)
	q := v.form0035(t)
	ensure(t, v.capture0035(q))
	out := v.submitted0037(t)
	a := approvalAction(out, "APPROVE")
	v.checker.call(t, approvalPath+"preview", a, 400)
	v.view(t, v.checker, out)
	approvalConfirm(t, v.checker, a)
	db := v.db.Client
	if db.HcmPerNumberHold.Query().CountX(v.ctx) != 1 || db.HcmPerSeat.Query().CountX(v.ctx) != 2 || db.HcmExecution.Query().CountX(v.ctx) != 1 {
		t.Fatal("原件通过后未生成唯一本次预留和执行")
	}
}

// TestPER0037ReviewChange 七项通过后再改期，或仅替换卡照，原核验均不能继续送审。
func TestPER0037ReviewChange(t *testing.T) {
	v := start0035(t)
	q := v.form0035(t)
	ensure(t, v.capture0035(q))
	v.verifyAllEntries37(t)
	in := approvalAction(v.draft, "SUBMIT")
	v.reader.call(t, approvalPath+"preview", in, 200)
	db, day := v.db.Client, *v.d.EffectiveOn
	// 改期时即使证件和卡都没有换，旧到期日结论也应失效。
	db.HcmPerDocket.UpdateOneID(v.d.ID).SetEffectiveOn(day.AddDate(0, 0, 1)).AddVersion(1).ExecX(v.ctx)
	v.reader.call(t, approvalPath+"preview", in, 409)
	db.HcmPerDocket.UpdateOneID(v.d.ID).SetEffectiveOn(day).AddVersion(1).ExecX(v.ctx)
	v.reader.call(t, approvalPath+"preview", in, 200)
	db.HcmPerAsset.UpdateOneID(q.Form.Photos[0].ID).SetSupersededAt(time.Now().UTC()).AddVersion(1).ExecX(v.ctx)
	v.reader.call(t, approvalPath+"preview", in, 409)
}
