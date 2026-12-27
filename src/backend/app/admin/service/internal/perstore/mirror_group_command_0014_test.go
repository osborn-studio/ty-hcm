// 镜像命令须属于本次办理，错误归属或跨组重复使用均在首次写入前拒绝。
package perstore

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// TestPER0014MirrorCommands 分别核验两种命令，另一方及其原件保持有效。
func TestPER0014MirrorCommands(t *testing.T) {
	t.Run("两种对象和已完成命令", completedCommands14)
	t.Run("同账套无关旧命令", unrelatedCommand14)
	t.Run("另一组审核用过", reusedReviewCommand14)
	t.Run("另一组证据用过", reusedEvidenceCommand14)
	// 只破坏第二镜像，防止先写第一账套再发现关联错误。
	for name, edit := range invalidCommands14() {
		t.Run("办理/"+name, func(t *testing.T) {
			f := newMirrorFixture14(t)
			edit(f.db.HcmCommand.UpdateOneID(f.rows[1].Maker.Command)).ExecX(f.ctx)
			f.reject(flow.ErrConflict)
		})
		t.Run("核对/"+name, func(t *testing.T) {
			f := newMirrorFixture14(t)
			edit(f.db.HcmCommand.UpdateOneID(f.rows[1].Checker.Command)).ExecX(f.ctx)
			f.reject(flow.ErrConflict)
		})
	}
}

// invalidCommands14 在同账套内分别替换动作、对象、实际人和受理回执。
func invalidCommands14() map[string]func(*ent.HcmCommandUpdateOne) *ent.HcmCommandUpdateOne {
	type change = ent.HcmCommandUpdateOne
	return map[string]func(*change) *change{
		"其他动作": func(c *change) *change { return c.SetActionCode("PER_DRAFT_SAVE") },
		"其他人":  func(c *change) *change { return c.SetActorKey("prior-actor") },
		"其他原单": func(c *change) *change { return c.SetObjectKey("case:999") },
		"其他修订": func(c *change) *change { return c.SetObjectKey("revision:999") },
		"无原单号": func(c *change) *change { return c.SetObjectKey("case") },
		// 原单号相同时仍要防止借用上一次修订的回执。
		"旧修订回执": func(c *change) *change { return c.SetResultRef("999") },
		"未受理":   func(c *change) *change { return c.SetOutcome("REJECTED") },
		"未选账":   func(c *change) *change { return c.ClearBookID() },
	}
}

// completedCommands14 与默认夹具反向使用原单和修订对象，已完成的命令仍须对应本次修订。
func completedCommands14(t *testing.T) {
	f := newMirrorFixture14(t)
	row := f.rows[1]
	f.db.HcmCommand.UpdateOneID(row.Maker.Command).SetOutcome("COMPLETED").
		SetObjectKey("revision:" + strconv.FormatInt(row.Revision.Revision, 10)).ExecX(f.ctx)
	f.db.HcmCommand.UpdateOneID(row.Checker.Command).SetOutcome("COMPLETED").
		SetObjectKey("case:" + strconv.FormatInt(row.Revision.Case, 10)).ExecX(f.ctx)
	// 检查两份镜像和全部明细都已落账。
	proof, err := f.decide(f.rows)
	if err != nil {
		t.Fatal(err)
	}
	f.checkCommitted(proof)
}

// priorGroup 在受理账套的同一批次保留另一组真实原单和修订。
func (f *mirrorFixture14) priorGroup() *ent.HcmRevision {
	c := f.db.HcmCase.Create().SetTenantID(1).SetBookID(1).SetBusinessCode("PER").SetObjectKey("previous").
		SetCompanyKey("co1").SetCurrentNo(1).SaveX(f.ctx)
	r := f.db.HcmRevision.Create().SetTenantID(1).SetBookID(1).SetCaseID(c.ID).SetRevisionNo(1).SetOwnerMemberID(10).SetOwnerBindingID(20).
		SetSubjectKey("prior-employee").SetFormKey("review").SetFormVersion("1").SetPayload([]byte("{}")).SetFlowRuleID(1).SetSnapshot([]byte("{}")).
		SetSubmittedAt(time.Now()).SetSubmitterBindingID(20).SetAcceptNo("prior-accept").SetApprovalState("APPROVED").SetDecidedAt(time.Now()).SaveX(f.ctx)
	// 旧组不属于本次尝试，不能靠按本组修订查已用命令发现冲突。
	f.db.HcmPerGroup.Create().SetTenantID(1).SetBookID(1).SetBatchID(1).SetGroupKey("previous").SetDigest(strings.Repeat("1", 64)).
		SetState("APPLIED").SetSelectedAt(time.Now()).SetCaseID(c.ID).SetRevisionID(r.ID).ExecX(f.ctx)
	return r
}

// unrelatedCommand14 同一核对人、账套、动作和成功状态仍不足以替代本次命令。
func unrelatedCommand14(t *testing.T) {
	f := newMirrorFixture14(t)
	old := f.reviewCommand(f.priorGroup(), "previous")
	f.rows[0].Checker.Command = old.ID
	f.rejectBeforeWrite(flow.ErrConflict)
}

// reusedReviewCommand14 另一组审核已经指向本次命令，即使证据没有占用也须拒绝。
func reusedReviewCommand14(t *testing.T) {
	f := newMirrorFixture14(t)
	r := f.priorGroup()
	maker := f.submitCommand(r, "prior-submit")
	f.db.HcmPerReview.Create().SetTenantID(1).SetBookID(1).SetRevisionID(r.ID).SetKind("REVIEW").SetObjectKey(*r.SubjectKey).
		SetMemberID(10).SetBindingID(20).SetActorKey("maker").SetCommandID(maker.ID).
		SetBasisDigest(strings.Repeat("1", 64)).SetGeneration(1).SetState("APPROVED").SetVerdict("APPROVED").
		SetCheckMemberID(30).SetCheckBindingID(40).SetCheckActorKey("checker").SetCheckCommandID(f.rows[0].Checker.Command).SetDecidedAt(time.Now()).ExecX(f.ctx)
	f.rejectBeforeWrite(flow.ErrConflict)
}

// reusedEvidenceCommand14 不同修订不会触发证据唯一冲突，必须主动反查命令。
func reusedEvidenceCommand14(t *testing.T) {
	f := newMirrorFixture14(t)
	r := f.priorGroup()
	f.db.HcmPerEvidence.Create().SetTenantID(1).SetBookID(1).SetMemberID(30).SetBindingID(40).
		SetActorKey("checker").SetCommandID(f.rows[0].Checker.Command).SetRevisionID(r.ID).
		SetEventKey("REVIEW").SetEdition(1).SetBasis([]byte("{}")).SetDigest(strings.Repeat("2", 64)).ExecX(f.ctx)
	f.rejectBeforeWrite(flow.ErrConflict)
}
