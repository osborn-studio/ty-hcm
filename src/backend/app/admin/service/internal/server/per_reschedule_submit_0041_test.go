// 改期提交拒绝不得留下未送审的空关联单。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0041SubmitRequiresExpiry 没有有效期结论时，提交拒绝且原子回滚。
func TestPER0041SubmitRequiresExpiry(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	original := x.register0037(t)
	v, _ := x.approve0037(t, original)
	day := original.EffectiveOn.AddDate(0, 0, 1).Format(time.DateOnly)
	q := object{"caseId": fmt.Sprint(original.CaseID), "revisionId": fmt.Sprint(original.RevisionID), "day": day,
		"reason": "员工实际到店日变化", "requestId": "date-submit-expiry"}
	v.reader.call(t, "enterprise-personnel-reschedule/submit", q, 409)
	if x.db.Client.HcmPerDocket.Query().Where(d.Kind("ENTRY_DATE")).CountX(x.ctx) != 0 {
		t.Fatal("拒绝改期留下空子单")
	}
}

// TestPER0041SubmitAndReadHTTP 有效结论下同事务送审，重放只回同一子单。
func TestPER0041SubmitAndReadHTTP(t *testing.T) {
	x, v, original := rescheduleApproved41(t)
	day := original.EffectiveOn.AddDate(0, 0, -1).Format(time.DateOnly)
	q := object{"caseId": fmt.Sprint(original.CaseID), "revisionId": fmt.Sprint(original.RevisionID), "day": day,
		"reason": "员工实际到店日变化", "requestId": "date-submit-success"}
	preview := v.reader.call(t, "enterprise-personnel-reschedule/preview", object{"caseId": q["caseId"], "revisionId": q["revisionId"], "day": day, "requestId": "date-submit-preview"}, 200)
	if preview["action"] != "PLAN" {
		t.Fatal("提交前预览未放行", preview)
	}
	out := v.reader.call(t, "enterprise-personnel-reschedule/submit", q, 200)
	x.checkDateSubmit41(t, v, q, out)
}

// checkDateSubmit41 提交重放、数据库和按请求回读均指向同一子单。
func (x *formal0037) checkDateSubmit41(t *testing.T, v *intake0035, q, out object) {
	t.Helper()
	again := v.reader.call(t, "enterprise-personnel-reschedule/submit", q, 200)
	if out["caseId"] == "" || out["caseId"] != again["caseId"] || out["revisionId"] != again["revisionId"] {
		t.Fatal("重放产生了另一份改期", out, again)
	}
	if x.db.Client.HcmPerDocket.Query().Where(d.Kind("ENTRY_DATE")).CountX(x.ctx) != 1 {
		t.Fatal("改期子单数量不为1")
	}
	read := v.reader.call(t, "enterprise-personnel-reschedule/read", object{"caseId": q["caseId"], "requestId": q["requestId"]}, 200)
	if read["caseId"] != out["caseId"] || read["state"] != out["state"] {
		t.Fatal("回读不是本次送审结果", read, out)
	}
}

// approveCurrent0037 用正式识别与审批链取得明确的未过期结论。
func approveCurrent0037(t *testing.T, x *formal0037, original *ent.HcmPerDocket) (*intake0035, object) {
	t.Helper()
	v := x.fill0037(t, original)
	for _, field := range []per.PhotoField{per.IDType, per.IDName, per.IDNumber, per.CardNumber, per.CardBank, per.CardHolder} {
		v.verifyField0037(t, field)
	}
	v.readCurrent41(t)
	v.checkCurrent41(t)
	v.verifyRest0037(t)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, v.checker, sent)
	return v, approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
}

// readCurrent41 用合成照片走识别服务的领取、读图和结果回传。
func (v *intake0035) readCurrent41(t *testing.T) {
	t.Helper()
	repo, err := v.platform.PersonnelRecognitionRepo(identity22(t, v.reader), "LOCAL")
	ensure(t, err)
	// 按实际领取引擎计算整单依据，不能沿用人工核验的逐项摘要。
	job := currentJob22(t, v.d, per.IDExpiry, "LOCAL")
	lease, err := repo.Claim(identity22(t, v.reader), job)
	if err != nil {
		t.Fatal("领取有效期识别", err)
	}
	image, err := repo.Photo(identity22(t, v.reader), lease)
	if err != nil || len(image) == 0 {
		t.Fatal("读取合成证件照片", err)
	}
	// 读图后立即擦除原文。
	clear(image)
	_, err = repo.Finish(identity22(t, v.reader), lease, per.Observation{Text: "2099-01-01"})
	if err != nil {
		t.Fatal("写回有效期识别", err)
	}
}

// checkCurrent41 人工核验应沿用未过期的识别结果。
func (v *intake0035) checkCurrent41(t *testing.T) {
	t.Helper()
	reading := v.db.Client.HcmPerRecognition.Query().OnlyX(v.ctx)
	if reading.Verdict == nil || *reading.Verdict != string(per.CurrentID) {
		t.Fatal("正式识别结论不是未过期", reading.Verdict)
	}
	v.verifyField0037(t, per.IDExpiry)
	review := v.db.Client.HcmPerReview.Query().Where(r.ObjectKey("identity.expiry")).OnlyX(v.ctx)
	if review.Verdict == nil || *review.Verdict != "CONFIRMED" || review.State != "PASSED" || review.PhotoState == nil || *review.PhotoState != "CURRENT" {
		t.Fatal("人工核验未沿用正式识别结论", review.Verdict, review.State)
	}
}
