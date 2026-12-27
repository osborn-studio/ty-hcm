// 同一原件对已有核验权限的人和只有审批权限的人分别核实。
package server_test

import (
	"bytes"
	"crypto/rand"
	"go-wind-admin/app/admin/service/internal/data"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
	"testing"
	"time"
)

// review0036 通过真实登录身份进入本企业的识别核实仓储。
func (v *intake0035) review0036(t *testing.T, f *fixture, field per.PhotoField, choice per.PhotoReview) error {
	t.Helper()
	ctx := identity22(t, f)
	repo, err := v.platform.PersonnelRecognition(ctx, service.LocalRecognition{})
	if err != nil {
		return err
	}
	j, err := data.CurrentPhoto(v.d, field, v.d.EffectiveOn.Format(time.DateOnly), "MANUAL")
	ensure(t, err)
	_, err = repo.Review(ctx, j, choice)
	return err
}

// TestPER0036ForeignCard 审批身份不能核本人材料，代录核验人也不能把已认定为他人的卡核通过。
func TestPER0036ForeignCard(t *testing.T) {
	v := start0035(t)
	ensure(t, v.capture0035(v.form0035(t)))
	db, ctx := v.db.Client, v.ctx
	input := bytes.Clone(v.d.Form)
	decision := per.PhotoReview{RequestKey: "foreign-id-" + rand.Text(), Choice: "PASS", Checked: true, Reason: "已核原件"}
	if v.review0036(t, v.checker, per.IDNumber, decision) == nil || v.review0036(t, v.checker, per.CardNumber, decision) == nil {
		t.Fatal("审批人借核看资格核实证件或卡号")
	}
	decision.Owner = "OTHER"
	if v.review0036(t, v.reader, per.CardHolder, decision) == nil || db.HcmPerReview.Query().Where(r.RevisionID(v.d.RevisionID)).ExistX(ctx) {
		t.Fatal("越权或他人卡写入通过结论")
	}
	// 经办核实为他人卡后只能提出退回，有权者也不可替换照片或原值。
	decision.RequestKey = "foreign-card-" + rand.Text()
	decision.Choice, decision.Reason = "RETURN", "已与本人核对，确属他人卡"
	ensure(t, v.review0036(t, v.reader, per.CardHolder, decision))
	row := db.HcmPerReview.Query().Where(r.RevisionID(v.d.RevisionID)).OnlyX(ctx)
	d := db.HcmPerDocket.GetX(ctx, v.d.ID)
	if row.State != "RETURN" || row.ReasonRef == nil || row.ObjectKey != string(per.CardHolder) || d.Version != v.d.Version || !bytes.Equal(input, d.Form) {
		t.Fatal("他人卡退回未留证或改写原件")
	}
	v.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
}
