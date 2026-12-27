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
	d := per.PhotoReview{RequestKey: "review-22", Choice: "PASS", Checked: true}
	if _, err := f.repo.Review(f.ctx, f.target.Job, d); err == nil {
		t.Fatal("换引擎绕过异常说明")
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

// TestPER0022Bank 无姓名须联系本人，真实他人卡即使填说明也不可放行。
func TestPER0022Bank(t *testing.T) {
	f := setup22(t)
	f.swapSlot("BANK_CARD", per.CardHolder)
	l := f.claim(t)
	if _, err := f.repo.Photo(f.ctx, l); err != nil {
		t.Fatal(err)
	}
	h, err := f.repo.Finish(f.ctx, l, per.Observation{NoName: true})
	if err != nil || h.Result != per.Unprinted {
		t.Fatal("未印姓名处理错误")
	}
	f.reviewOwner(t, l.Job)
}

// reviewOwner 有理由也不能替代本人核对。
func (f *scene22) reviewOwner(t *testing.T, j per.PhotoRequest) {
	d := per.PhotoReview{RequestKey: "review-22", Choice: "PASS", Checked: true, Owner: "OTHER", Reason: "已核实"}
	if _, err := f.repo.Review(f.ctx, j, d); err == nil {
		t.Fatal("允许他人卡")
	}
	d.Owner = "CONTACTED"
	if _, err := f.repo.Review(f.ctx, j, d); err != nil {
		t.Fatal(err)
	}
}

// TestPER0022ChangedDay 改期后旧比对和通过结论都不抵作新到期说明。
func TestPER0022ChangedDay(t *testing.T) {
	f := setup22(t)
	f.swapSlot("ID_BACK", per.IDExpiry)
	f.target.Target.Start = "2027-01-24"
	f.readExpiry(t, per.CurrentID)
	old := f.target.Job
	d := per.PhotoReview{RequestKey: "review-22", Checked: true, Choice: "PASS"}
	if _, err := f.repo.Review(f.ctx, old, d); err != nil {
		t.Fatal("有效证件不能人工通过")
	}
	f.changeDay(t, d)
}

// changeDay 经办改期待审，权威业务依据和本项核验代次已变化。
func (f *scene22) changeDay(t *testing.T, d per.PhotoReview) {
	f.target.Target.Start = "2027-01-26"
	f.target.Job.Generation++
	f.target.Job.Basis = strings.Repeat("e", 64)
	f.readExpiry(t, per.ExpiredID)
	d.RequestKey = "rescheduled-review-22"
	if _, err := f.repo.Review(f.ctx, f.target.Job, d); err == nil {
		t.Fatal("改期直接免说明通过")
	}
	d.Reason = "合成证件已提交补办"
	if _, err := f.repo.Review(f.ctx, f.target.Job, d); err != nil {
		t.Fatal("填写说明后仍不能核实")
	}
}

// readExpiry 对同一份照片重复取证，核对各次提交时的日期。
func (f *scene22) readExpiry(t *testing.T, want per.PhotoResult) {
	l := f.claim(t)
	if _, err := f.repo.Photo(f.ctx, l); err != nil {
		t.Fatal(err)
	}
	h, err := f.repo.Finish(f.ctx, l, per.Observation{Text: "2027-01-25"})
	if err != nil || h.Result != want {
		t.Fatal("未按最新改期日计算")
	}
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
