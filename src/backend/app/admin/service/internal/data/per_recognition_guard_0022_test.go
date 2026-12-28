// 核查换引擎、未授权读取、槽位与真实原件状态等反例。
package data

import (
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0022Unseen 必须有本次领取匹配的已提交原件查看记录。
func TestPER0022Unseen(t *testing.T) {
	f := setup22(t)
	l := f.claim(t)
	if _, err := f.repo.Finish(f.ctx, l, per.Observation{Text: "合成误读"}); err == nil {
		t.Fatal("没有查阅记录也能采纳")
	}
	if _, err := f.repo.Photo(f.ctx, l); err != nil {
		t.Fatal(err)
	}
	// 照片领取与当前查看绑定必须一致。
	f.target.Binding++
	if _, err := f.repo.Finish(f.ctx, l, per.Observation{Text: "合成误读"}); err == nil {
		t.Fatal("换绑仍可采纳")
	}
}

// TestPER0022Existing 换版不可用新领取绕过原异常，禁止第二份结论使人工无法复核。
func TestPER0022Existing(t *testing.T) {
	f := setup22(t)
	l := f.claim(t)
	if _, err := f.repo.Photo(f.ctx, l); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.Finish(f.ctx, l, per.Observation{Text: "合成误读"}); err != nil {
		t.Fatal(err)
	}
	// 只改变引擎版本，业务依据和照片仍相同。
	f.target.Job.Engine = "synthetic-2"
	if _, err := f.repo.Claim(f.ctx, f.target.Job); err == nil {
		t.Fatal("已比对项再次领取")
	}
}

// TestPER0022Passport 合成资料页只能人工，不能跨槽位识别。
func TestPER0022Passport(t *testing.T) {
	f := setup22(t)
	f.target.Target.OtherDocument = true
	if _, err := f.repo.Claim(f.ctx, f.target.Job); err == nil {
		t.Fatal("非居民证件不能冒用人像面")
	}
	// 以合成资料页替代人像面，保持同一事务测试模式。
	f.swapSlot("ID_INFO", per.IDName)
	l := f.claim(t)
	if !l.Manual {
		t.Fatal("其他证件仍自动识别")
	}
	if _, err := f.repo.Photo(f.ctx, l); err == nil {
		t.Fatal("护照原文送识别")
	}
	h, err := f.repo.Finish(f.ctx, l, per.Observation{Unavailable: true})
	if err != nil || h.Result != per.NoReading {
		t.Fatal("资料页未转人工")
	}
}

// swapSlot 用合成像素构造其他材料，不读取外部样本。
func (f *scene22) swapSlot(category string, field per.PhotoField) {
	f.target.Job.Field = field
	f.target.Target.Field = field
	f.target.Asset.Category = category
	f.repo.Store.DB.HcmPerAsset.UpdateOneID(f.target.Job.Asset).SetCategory(category).ExecX(f.ctx)
}

// TestPER0022Oversize 超过任何单项范围的无效输出不得整段落库。
func TestPER0022Oversize(t *testing.T) {
	f := setup22(t)
	l := f.claim(t)
	if _, err := f.repo.Photo(f.ctx, l); err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("合成无效输出", 120)
	h, err := f.repo.Finish(f.ctx, l, per.Observation{Text: text})
	if err != nil || h.Result != per.Obscured {
		t.Fatal("超长读数必须标记看不清")
	}
	f.checkBounded(t, text)
}

// checkBounded 只记无法辨认，拒绝储存引擎返回的额外字段。
func (f *scene22) checkBounded(t *testing.T, text string) {
	db := f.repo.Store.DB
	row := db.HcmPerRecognition.Query().OnlyX(f.ctx)
	if row.ResultSecretID == nil {
		t.Fatal("缺少识别结果")
	}
	secret := db.HcmPerSecret.GetX(f.ctx, *row.ResultSecretID)
	raw, err := f.repo.Store.Keys.verify(secret)
	if err != nil || strings.Contains(string(raw), text) {
		t.Fatal("完整无效输出被持久化")
	}
}

// TestPER0022LegacyReview 旧核实动作在识别仓储不再开启事务，即使原件可用也只能走逐项核验。
func TestPER0022LegacyReview(t *testing.T) {
	f := setup22(t)
	tx, err := f.repo.open(f.ctx, f.target.Job, "REVIEW")
	if err == nil {
		if rollback := tx.Rollback(); rollback != nil {
			t.Fatal(rollback)
		}
		t.Fatal("旧核实动作未退役")
	}
}
