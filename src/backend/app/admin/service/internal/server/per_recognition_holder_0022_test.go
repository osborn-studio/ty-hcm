// 清晰无可靠读数、明确未印名、反光不能共用同一个持卡人提示。
package server_test

import (
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// bankCatalog22 本例经办人在同一份授权内取得工资卡各项核实资格。
func bankCatalog22(items []object) []object {
	items = fieldCatalog13(items)
	fields := items[len(items)-1]["profile"].(object)["fields"].(object)
	for _, field := range []string{"bank.name", "bank.number", "bank.holder"} {
		fields[field] = []string{"read"}
	}
	fields["bank.photo"] = []string{"original"}
	return items
}

// bank22 工资卡独立于证件原件，只按姓名资料比对。
func (v *verification22) bank22(t *testing.T, tx *ent.Tx) {
	t.Helper()
	row := tx.HcmPerSecret.GetX(v.ctx, v.file.Secret)
	u := data.SecretUse{Tenant: 1, Book: 1, Case: v.d.CaseID, Subject: v.d.SubjectKey, Company: v.d.CompanyKey, Command: *row.CommandID, Scope: rand.Text()}
	ref, err := v.store.Write(v.ctx, tx, data.SecretWrite{Use: u, Item: "ASSET", Plain: v.body})
	ensure(t, err)
	a := tx.HcmPerAsset.Create().SetTenantID(1).SetSecretID(ref.ID).SetCategory("BANK_CARD").SetSeq(1).SetEdition(1).
		SetFieldSet([]byte(`{"category":"BANK_CARD","extension":"png"}`)).SetFirstAt(time.Now()).SetSizeBytes(int64(len(v.body))).SaveX(v.ctx)
	v.card = per.Original{ID: a.ID, Edition: 1, Category: a.Category, Secret: ref.ID, UID: ref.UID, Scope: u.Scope}
}

// TestPER0022Holder 清晰无候选必须先验印名，反光仍提示看不清，只有明确没印名才提示联系本人。
func TestPER0022Holder(t *testing.T) {
	for wire, result := range map[string]per.PhotoResult{"=CHECK_PRINT": per.NoReading, "=UNPRINTED": per.Unprinted, "?": per.Obscured} {
		t.Run(string(result), func(t *testing.T) {
			v := setupCatalog22(t, bankCatalog22)
			j := v.job(t, per.CardHolder)
			svc := v.reader22(t, 'H', wire)
			h, err := svc.Run(v.ctx, j)
			ensure(t, err)
			checkHolder22(t, h, result)
			v.noName22(t, j)
		})
	}
}

// checkHolder22 未知时员工不收到无姓名结论，HR 获得核对顺序和确认后的处理提示。
func checkHolder22(t *testing.T, h per.PhotoHint, want per.PhotoResult) {
	t.Helper()
	if h.Result != want || !strings.Contains(h.Instruction(), "联系本人核实并写明核实方式") {
		t.Fatal("没有区分印名状态或未提示核实方式")
	}
	if want != per.Unprinted && !strings.Contains(h.Instruction(), "是否印有姓名") {
		t.Fatal("未交人工确认印名")
	}
	if want == per.NoReading && h.Reminder() != "" || want == per.Obscured && !strings.Contains(h.Reminder(), "建议重拍") ||
		want == per.Unprinted && h.Reminder() != "卡上没有姓名，HR 将向你核实" {
		t.Fatal("员工提示错误")
	}
}

// noName22 HR 确认卡上未印名后须联系本人并留说明，不能用看过原件代替。
func (v *verification22) noName22(t *testing.T, j per.PhotoRequest) {
	t.Helper()
	withVerifyForm36(t, v.originals21, func() {
		key := viewKeyForAsset36(t, v.originals21, j.Asset, j.Edition)
		req := itemRequest36(itemTarget36(t, v.originals21), verifyItemKey37(j.Field), j.Generation)
		req["readKey"], req["explanation"] = key, "合成说明"
		// 未向本人核实不能通过。
		v.reader.call(t, verifyPath+"item/verify", req, 400)
		// 已核实但未写明核实方式仍不能通过。
		req["ownerConfirmed"], req["explanation"] = true, ""
		v.reader.call(t, verifyPath+"item/verify", req, 400)
		// 已联系本人且写明核实方式后方可通过。
		req["explanation"] = "已电话核实为本人卡"
		v.reader.call(t, verifyPath+"item/verify", req, 200)
	})
	row := v.db.Client.HcmPerReview.Query().OnlyX(v.ctx)
	if row.ReasonRef == nil || row.State != "PASSED" || row.Verdict == nil || *row.Verdict != "CONFIRMED" {
		t.Fatal("缺持卡人核实说明")
	}
}
