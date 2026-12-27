// 使用登记中的当前修订取业务种类、两侧人员与目标公司。
package server_test

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPER0053InboundMatter 原始登记 MOVE 的跨公司调入与同人恢复互斥。
func TestPER0053InboundMatter(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	a.openMatter53(t, "MOVE", "APPROVED")
	a.reader.call(t, approvalPath+"preview", correction53(done, ""), 409)
}

// TestPER0053OtherRootMatter 合拆从另一侧登记也应拦住。
func TestPER0053OtherRootMatter(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	a.openMatter53(t, "RESOLUTION", "APPROVED")
	a.reader.call(t, approvalPath+"preview", correction53(done, ""), 409)
}

// TestPER0053BeforeSubmit 另一公司尚在核查时可先恢复，旧核查应失效。
func TestPER0053BeforeSubmit(t *testing.T) {
	a, done := restoredEnv53(t, 0)
	row := a.openMatter53(t, "ENTRY", "VERIFY")
	sent := approvalConfirm(t, a.reader, correction53(done, ""))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	got := db.HcmPerDocket.Query().Where(d.ID(row.ID)).OnlyX(ctx)
	if got.MatchEpoch <= row.MatchEpoch || got.BasisDigest == row.BasisDigest || db.HcmPerEmployment.Query().OnlyX(ctx).ExitRef != nil {
		t.Fatal("恢复后旧核查仍可沿用")
	}
}

// openMatter53 在同一企业另一公司单独建立实际登记，原单工作号不同。
func (a *closing0017) openMatter53(t *testing.T, kind, stage string) *ent.HcmPerDocket {
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	db := tx.Client()
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	subject, form, raw := a.otherPayload53(kind, p.PersonKey)
	b := a.row
	c := db.HcmCase.Create().SetTenantID(1).SetBookID(b.BookID).SetCompanyKey("co2").SetBusinessCode("PER").SetObjectKey("other-" + kind).SaveX(ctx)
	v := db.HcmRevision.Create().SetTenantID(1).SetCaseID(c.ID).SetBookID(c.BookID).SetRevisionNo(c.CurrentNo).SetOwnerMemberID(b.OwnerMemberID).
		SetOwnerBindingID(b.OwnerBindingID).SetFormKey(form).SetFormVersion("v1").SetBusinessDate(a.day).SetPayload(raw).SetSnapshot(raw).SetApprovalState("DRAFT")
	// 只有已送审的单有审批和受理号。
	if stage == "APPROVED" {
		v.SetApprovalState(stage).SetSubmittedAt(time.Now()).SetSubmitterBindingID(b.OwnerBindingID).SetAcceptNo("other-approved").SetFlowRuleID(*b.FlowRuleID)
	}
	r := db.HcmPerDocket.Create().SetTenantID(1).SetBookID(c.BookID).SetCaseID(c.ID).SetRootCaseID(c.ID).SetRevisionID(v.SaveX(ctx).ID).
		SetKind(kind).SetSubjectKey(subject).SetCompanyKey("co2").SetOrgID(4001).SetOwnerMember(b.OwnerMemberID).SetOwnerBindingID(b.OwnerBindingID).
		SetStage(stage).SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest("old-check").SetForm([]byte("{}")).SaveX(ctx)
	ensure(t, tx.Commit())
	return r.Unwrap()
}

// otherPayload53 提供真实业务轴和核查对象，原始登记不暴露目标公司或另一侧人员。
func (a *closing0017) otherPayload53(kind, subject string) (string, string, []byte) {
	term := object{"axis": "TRANSFER", "company": "co2", "effectiveOn": a.day.Format(time.DateOnly)}
	form := "transfer"
	switch kind {
	case "ENTRY":
		return subject, "entry", []byte("{}")
	case "MOVE":
		term["target"] = object{"company": "co1"}
	case "RESOLUTION":
		term["axis"] = "RESOLUTION"
		term["resolution"] = object{"fromKey": "another", "toKey": subject}
		subject, form = "another", "resolution"
	}
	raw, _ := json.Marshal(object{"Term": term})
	return subject, form, raw
}
