// 接手范围只包括真实在办和当前主职，登记缺人员编号时按同根稳定键核实。
package server_test

import (
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/pkg/entgo/viewer"
)

// candidateTransfer16 在同一企业另建跨店调动单，允许只登记稳定键。
func (a *takeoverSample) candidateTransfer16(t *testing.T, key string, person *int64) *ent.HcmPerDocket {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	c := tx.HcmCase.Create().SetTenantID(1).SetBookID(1).SetBusinessCode("PER").SetCompanyKey("co1").SetObjectKey("move-" + key).SaveX(ctx)
	rule := tx.HcmFlowRule.Query().Where(hcmflowrule.BusinessCode("PER")).OnlyX(ctx)
	r := tx.HcmRevision.Create().SetTenantID(1).SetBookID(1).SetCaseID(c.ID).SetRevisionNo(c.CurrentNo).SetOwnerMemberID(a.docket.OwnerMember).
		SetOwnerBindingID(a.docket.OwnerBindingID).SetFormKey("transfer").SetFormVersion("v1").SetBusinessDate(time.Now()).
		SetPayload([]byte("{}")).SetSnapshot([]byte("{}")).SetFlowRuleID(rule.ID).SetApprovalState("PENDING").SetCurrentStep(1).
		SetSubmittedAt(time.Now()).SetSubmitterBindingID(a.docket.OwnerBindingID).SetAcceptNo("move-" + key).SaveX(ctx)
	// 仅调动登记的另一端在二店。
	d := tx.HcmPerDocket.Create().SetTenantID(1).SetBookID(1).SetCaseID(c.ID).SetRootCaseID(c.ID).SetRevisionID(r.ID).
		SetKind("TRANSFER").SetSubjectKey(key).SetNillablePersonID(person).SetCompanyKey("co1").SetOrgID(4001).SetOtherOrgID(4002).
		SetOwnerMember(r.OwnerMemberID).SetOwnerBindingID(r.OwnerBindingID).SetStage("PENDING").SetFillMode("NONE").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest("move").SetForm([]byte("{}")).SaveX(ctx)
	ensure(t, tx.Commit())
	return d.Unwrap()
}

// candidateNames16 已有一个同名候选。原办理人当前仍有本店权限。
func candidateNames16(t *testing.T) *takeoverSample {
	t.Helper()
	a := takeoverFixture(t)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	a.nameRow(t, "P0008")
	(&transferEnv{termEnv: &termEnv{approvalEnv: a.approvalEnv}}).receivingOrg(t)
	return a
}

// TestPER0016KeyNames 别人的跨店在办不干扰，异名旧档即使没有登记人员号也须计入。
func TestPER0016KeyNames(t *testing.T) {
	a := candidateNames16(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	root := db.HcmPerPerson.Query().OnlyX(ctx)
	old := a.nameCandidate(t, "P0010")
	db.HcmPerPerson.UpdateOne(old).SetDisplayName("旧名").SetState("MERGED").SetCanonicalID(root.ID).AddVersion(1).ExecX(ctx)
	a.revokeEntry0016(t)
	a.candidateTransfer16(t, "unrelated", nil)
	a.officer.call(t, approvalPath+"preview", a.in, 200)
	a.candidateTransfer16(t, old.PersonKey, nil)
	a.officer.call(t, approvalPath+"preview", a.in, 403)
}

// TestPER0016AppliedNames 调出单在审批中必须验二店，真实生效后不能借历史二店随意换人。
func TestPER0016AppliedNames(t *testing.T) {
	a := candidateNames16(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	d := a.candidateTransfer16(t, p.PersonKey, &p.ID)
	db.HcmPerDocket.UpdateOne(d).SetOrgID(4002).SetOtherOrgID(4001).AddVersion(1).ExecX(ctx)
	a.revokeEntry0016(t)
	a.officer.call(t, approvalPath+"preview", a.in, 403)
	// 只改展示阶段不足以解除在办保护。
	db.HcmPerDocket.UpdateOne(d).SetStage("APPLIED").AddVersion(1).ExecX(ctx)
	a.officer.call(t, approvalPath+"preview", a.in, 403)
	a.finishTransfer16(t, d)
	approvalConfirm(t, a.officer, a.in)
}

// finishTransfer16 同版审批完成并有生效时间、回执和事实引用。
func (a *takeoverSample) finishTransfer16(t *testing.T, d *ent.HcmPerDocket) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.UpdateOneID(d.RevisionID).SetApprovalState("APPROVED").ClearCurrentStep().AddVersion(1).SaveX(ctx)
	db.HcmExecution.Create().SetTenantID(1).SetBookID(1).SetRevisionID(r.ID).SetInitiatorBindingID(r.OwnerBindingID).
		SetOwnerMemberID(r.OwnerMemberID).SetInstructionKey("move").SetExecutorKey("local").SetHandlerCode("PER_TRANSFER").
		SetEffectKey("move").SetInputDigest(strings.Repeat("c", 64)).SetDueAt(time.Now()).SetState("APPLIED").
		SetFinishedAt(time.Now()).SetReceiptKey("applied").SetResultRef("registered").ExecX(ctx)
}
