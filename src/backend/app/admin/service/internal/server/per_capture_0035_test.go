// 填写与原件使用同一锁内资料，审批集合只包含证件，比对才允许取本人银行卡。
package server_test

import (
	"bytes"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"
	"time"
)

// form0035 使用本次已归单的两份不同原件，号码只用合成区划。
func (v *intake0035) form0035(t *testing.T) data.EntryCapture {
	t.Helper()
	v.file = v.attach0035(t, "ID_BOTH", 1)
	card := v.attach0035(t, "BANK_CARD", 1)
	f := per.EntryForm{Name: "合成姓名", Phone: "+8613900000000", Document: "ID", Number: "99000020000229001X", Holder: "合成姓名", Bank: "合成银行", Card: "0000 1234 5678"}
	f.Proof = per.OriginalSet{Files: []per.Original{v.file}, Document: f.Document, Confirmed: true}
	f.Photos = []per.Original{card}
	format := per.EntryFormat{Phone: func(phone string) bool { return phone == f.Phone }}
	return data.EntryCapture{Store: v.store, Command: v.command(t, "PER_ENTRY_SUBMIT"), Form: f, Format: format}
}

// capture0035 锁内调用资料服务，外层模拟第 4 批验过声明后的原单切步。
func (v *intake0035) capture0035(q data.EntryCapture) error {
	ctx := v.ctx
	return roles.AttemptTransaction(ctx, v.db.Client, func(tx *ent.Tx) error {
		doc, err := v.self.Page.Lock(ctx, tx, v.self.Actor)
		if err != nil {
			return err
		}
		raw, err := q.Seal(ctx, tx, doc)
		if err != nil {
			return err
		}
		// 真实本人签署和开户留待第 4 批的统一写入入口。
		v.d, err = tx.HcmPerDocket.UpdateOne(doc).SetForm(raw).SetStage("VERIFY").AddFillEpoch(1).AddVersion(1).Save(ctx)
		return err
	}).Err
}

// TestPER0035SealedForm 缺用途、旧照片及他人的密文均不进入核验，不复制任何资料原文。
func TestPER0035SealedForm(t *testing.T) {
	v := start0035(t)
	q := v.form0035(t)
	wrong := q
	wrong.Store.Keys = keys0034(t, "ASSET", "ID", "NAME", "PHONE")
	if v.capture0035(wrong) == nil {
		t.Fatal("缺卡密钥仍可提交")
	}
	wrong = q
	wrong.Form.Photos = []per.Original{q.Form.Photos[0]}
	wrong.Form.Photos[0].Scope = "another"
	if v.capture0035(wrong) == nil {
		t.Fatal("冒用其他份额的银行卡照片")
	}
	// 没有签署的双面件不按已查验处理。
	wrong = q
	wrong.Form.Proof.Confirmed = false
	if v.capture0035(wrong) == nil {
		t.Fatal("未经勾选的合件")
	}
	ensure(t, v.capture0035(q))
	v.verify0035(t, q.Form)
}

// verify0035 资料本身有独立用途和标记，原件服务及识别工具只接触冻结引用。
func (v *intake0035) verify0035(t *testing.T, f per.EntryForm) {
	t.Helper()
	set, err := data.DocketOriginals(v.d)
	if err != nil || len(set.Files) != 1 || set.Files[0] != v.file {
		t.Fatal("证件原件集不匹配")
	}
	for _, value := range []string{f.Name, f.Phone, f.Number, f.Card, f.Bank} {
		if bytes.Contains(v.d.Form, []byte(value)) {
			t.Fatal("原单带出资料原文")
		}
	}
	// 只有证件号码保留企业标记，电话和卡号用途不能合并。
	values := v.db.Client.HcmPerSecret.Query().Where(s.ItemIn("ID", "NAME", "CARD", "PHONE")).AllX(v.ctx)
	if len(values) != 4 {
		t.Fatal("发生漏写或失败事务未回滚", len(values))
	}
	for _, value := range values {
		if (value.Marker != nil) != (value.Item == "ID") || value.CaseID == nil || *value.CaseID != v.d.CaseID || value.Cipher == nil {
			t.Fatal("资料标记或用途归属不符")
		}
	}
	v.jobs0035(t)
}

// jobs0035 对照原件和证件、卡片的七项字段，持卡人只能来自员工姓名。
func (v *intake0035) jobs0035(t *testing.T) {
	t.Helper()
	var index struct {
		Fields map[per.PhotoField]data.Comparison `json:"comparisons"` // 各项依据
		Card   per.Original                       `json:"card"`        // 仅限卡照
	}
	ensure(t, json.Unmarshal(v.d.Form, &index))
	if len(index.Fields) != 7 || index.Fields[per.CardHolder].Value.ID != index.Fields[per.IDName].Value.ID {
		t.Fatal("持卡人非本人")
	}
	day := time.Now().UTC().Format(time.DateOnly)
	for field := range index.Fields {
		j, err := data.CurrentPhoto(v.d, field, day, "manual")
		card := field == per.CardBank || field == per.CardNumber || field == per.CardHolder
		if err != nil || j.Generation != 1 || (j.Asset == v.file.ID) == card || (j.Asset == index.Card.ID) != card {
			t.Fatal("照片依据不匹配", field)
		}
	}
}
