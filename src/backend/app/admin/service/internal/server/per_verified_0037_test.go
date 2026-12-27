// 让本人实际上传、填写、经办人工核实、审批原件展示及预留沿用同一修订。
package server_test

import (
	"crypto/rand"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
)

// reviewCatalog0037 经办人获准核准证件及银行卡，审批人始终只获证件原件。
func reviewCatalog0037(items []object) []object {
	rows := grantOriginal0015(fieldCatalog13(items))
	for _, row := range rows {
		if row["action"] == "verify" {
			fields := row["profile"].(object)["fields"].(object)
			fields["bank.photo"] = []string{"original"}
			for _, key := range []string{"bank.name", "bank.holder", "bank.number"} {
				fields[key] = []string{"read"}
			}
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

// verifyField0037 关闭识别引擎仍可按真实权限核实，例外说明照常密封。
func (v *intake0035) verifyField0037(t *testing.T, field per.PhotoField) {
	t.Helper()
	ctx := identity22(t, v.reader)
	repo, err := v.platform.PersonnelRecognition(ctx, service.LocalRecognition{})
	ensure(t, err)
	j, err := data.CurrentPhoto(v.d, field, v.d.EffectiveOn.Format(time.DateOnly), "MANUAL")
	ensure(t, err)
	d := per.PhotoReview{RequestKey: rand.Text(), Choice: "PASS", Checked: true, Reason: "已人工核查合成原件"}
	if field == per.CardHolder {
		d.Owner = "CONTACTED"
	}
	c, err := repo.Review(ctx, j, d)
	if err != nil || c.Choice != "PASS" || c.PhotoVersion != j.PhotoVersion {
		t.Fatal("本版原件核实失败", field, err)
	}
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
	for _, field := range []per.PhotoField{per.IDType, per.IDName, per.IDNumber, per.IDExpiry, per.CardNumber, per.CardBank, per.CardHolder} {
		v.verifyField0037(t, field)
	}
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
