// 验证真实合并已生效后，只能在双方均无新事实时撤销。
package localdb

import (
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// applied29 使用真实批准修订、已办成的执行回执和业务时刻。
func (f entryGuard) applied29(r *ent.HcmRevision, at time.Time) {
	ctx, c := f.ctx, f.db.Client
	key := rand.Text()
	rule := c.HcmFlowRule.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRuleKey(key).SetCompanyKey("company").
		SetBusinessCode("PER").SetFormKey(r.FormKey).SetRevisionNo(1).SetValidFrom(at.AddDate(-1, 0, 0)).SetValidUntil(at.AddDate(1, 0, 0)).
		SetScopeSpec([]byte("{}")).SetNodes([]byte("[{}]")).SetPublishedBy(r.OwnerMemberID).SaveX(ctx)
	c.HcmRevision.UpdateOne(r).SetSubmittedAt(at.Add(-time.Hour)).SetSnapshot([]byte("{}")).SetFlowRuleID(rule.ID).
		SetSubmitterBindingID(r.OwnerBindingID).SetAcceptNo(key).SetApprovalState("APPROVED").SetDecidedAt(at).AddVersion(1).ExecX(ctx)
	// 以执行实际生效时刻为界，不能用修订号大小代替先后。
	c.HcmExecution.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(r.ID).SetInitiatorBindingID(r.OwnerBindingID).
		SetOwnerMemberID(r.OwnerMemberID).SetInstructionKey(key).SetExecutorKey("local").SetHandlerCode("PER").SetEffectKey(key).
		SetInputDigest(f.draft.Registration.BodyDigest).SetDueAt(at).SetAttemptNo(1).SetState("APPLIED").SetReceiptKey(key).
		SetResultRef("done").SetFinishedAt(at).ExecX(ctx)
}

// splitRevision29 在另一原单中反向办理，申请本身不属于合并后的异动。
func (f entryGuard) splitRevision29(t *testing.T, d *ent.HcmPerDocket) int64 {
	t.Helper()
	c, ctx := f.db.Client, f.ctx
	rev := f.revision(t, d.CompanyKey, "resolution")
	r := c.HcmRevision.GetX(ctx, rev)
	c.HcmCase.UpdateOneID(r.CaseID).SetCorrectionOfID(d.CaseID).ExecX(ctx)
	row := c.HcmPerDocket.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRootCaseID(r.CaseID).SetCaseID(r.CaseID).
		SetRevisionID(rev).SetKind("RESOLUTION").SetSubjectKey(*r.SubjectKey).SetCompanyKey(d.CompanyKey).SetOrgID(d.OrgID).
		SetOwnerMember(d.OwnerMember).SetOwnerBindingID(d.OwnerBindingID).SetStage("DRAFT").SetFillMode("SELF").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest(d.BasisDigest).SetForm([]byte("{}")).SaveX(ctx)
	// 真实原单参与。
	p := perstore.DocketParticipant{Docket: row, Role: "HANDLER", CommandID: f.command("split", "operator"),
		Actor: flow.Actor{MemberID: uint32(row.OwnerMember), BindingID: row.OwnerBindingID, PersonKey: "operator"}}
	require.NoError(t, f.write(func(tx *ent.Tx) error { return p.Add(ctx, tx) }))
	return rev
}

// splitDraft29 从第一次合并的真实身份、工作和清单重建反向申请。
func (f entryGuard) splitDraft29(t *testing.T) directory.ResolutionApplication {
	t.Helper()
	c, ctx := f.db.Client, f.ctx
	f.draft.Registration.Subject = "subject"
	q := f.resolutionDraft(t)
	k := &q.Check
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	k.Prior = f.saveMerge29(d, k)
	c.HcmPerPerson.UpdateOneID(k.From.ID).SetCanonicalID(k.To.ID).SetState("MERGED").AddVersion(1).ExecX(ctx)
	c.HcmPerDocket.UpdateOne(d).SetStage("COMPLETED").AddVersion(1).ExecX(ctx)
	f.applied29(c.HcmRevision.GetX(ctx, d.RevisionID), time.Now().UTC())
	// 逐行反向接续原清单。
	k.From, k.To = k.To, k.From
	k.Kind, k.Maker.Action = "SPLIT", "SPLIT"
	f.draft.Registration.Subject = k.From.Key
	k.History = reverse29(k.Prior, f.splitRevision29(t, d))
	q.Compare = func(int64, []byte) string { return "MATCH" }
	return q
}

// saveMerge29 原始工作和首段按正式执行使用的键归档。
func (f entryGuard) saveMerge29(d *ent.HcmPerDocket, k *directory.ResolutionReview) []*ent.HcmPerResolution {
	c, ctx := f.db.Client, f.ctx
	job := k.From.Jobs[0].ID
	segment := c.HcmPerSegment.Query().Order(ent.Asc("id")).FirstX(ctx).ID
	var rows []*ent.HcmPerResolutionCreate
	for i, kind := range []string{"EMPLOYMENT", "SEGMENT"} {
		id := []int64{job, segment}[i]
		rows = append(rows, c.HcmPerResolution.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).
			SetOrdinal(int32(i+1)).SetKind("MERGE").SetTargetType(kind).SetTargetKey(fmt.Sprint(id)).SetOldPersonID(k.From.ID).
			SetNewPersonID(k.To.ID).SetBeforeRef("old").SetAfterRef("merged").SetProofRef("proof"))
	}
	return c.HcmPerResolution.CreateBulk(rows...).SaveX(ctx)
}

// reverse29 核准方向只允许按原目标反向。
func reverse29(prior []*ent.HcmPerResolution, rev int64) []*ent.HcmPerResolution {
	var out []*ent.HcmPerResolution
	for _, r := range prior {
		v := *r
		v.ID, v.RevisionID, v.Kind = 0, rev, "SPLIT"
		v.OldPersonID, v.NewPersonID = r.NewPersonID, r.OldPersonID
		v.BeforeRef, v.AfterRef = r.AfterRef, r.BeforeRef
		out = append(out, &v)
	}
	return out
}

// TestPER0029SplitChanges 每次使用真实两方和一张独立的拆回单，先证未变化可办。
func TestPER0029SplitChanges(t *testing.T) {
	for _, kind := range []string{"调店", "换岗", "新入职", "离职", "新交接", "新增执行", "原单"} {
		t.Run(kind, func(t *testing.T) {
			f := guardedEntry(t)
			q := f.splitDraft29(t)
			f.assertSplit29(t, q, "READY")
			f.change29(t, &q, kind)
			f.assertSplit29(t, q, "BLOCKED")
			verifyEntryGuard(t, f.db)
		})
	}
}

// assertSplit29 临时输入不论允许、拒绝都必须清空。
func (f entryGuard) assertSplit29(t *testing.T, q directory.ResolutionApplication, want string) {
	t.Helper()
	q.Raw = []byte("synthetic")
	q.Operator.At = time.Now().UTC()
	q.Check.At = q.Operator.At
	var plan directory.ResolutionPlan
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		var err error
		plan, err = q.Evaluate(f.ctx, tx)
		return err
	}))
	require.Equal(t, make([]byte, len(q.Raw)), q.Raw)
	require.Equal(t, want, plan.State)
}

// change29 模拟合并后另一家公司或原公司新增的独立业务。
func (f entryGuard) change29(t *testing.T, q *directory.ResolutionApplication, kind string) {
	t.Helper()
	c, ctx := f.db.Client, f.ctx
	job := q.Check.From.Jobs[0].ID
	f.draft.Registration.Subject = q.Check.From.Key
	if kind == "新入职" {
		p := c.HcmPerPerson.GetX(ctx, q.Check.From.ID)
		next := f.resolutionWork(t, p, "new-company")
		q.Check.From.Jobs = append(q.Check.From.Jobs, next)
		q.Check.Maker.Works = append(q.Check.Maker.Works, next.ID)
		return
	}
	// 同一工作内的变动要保留原工作号主，避免因号主变化被拒。
	if kind == "调店" || kind == "换岗" || kind == "离职" {
		f.changeSegment29(t, q, kind)
		return
	}
	rev := f.revision(t, "other", "transfer")
	f.addEvent29(c.HcmRevision.GetX(ctx, rev), job, kind)
}

// changeSegment29 在工作账套内按原任职段记录变更，其他归属不变。
func (f entryGuard) changeSegment29(t *testing.T, q *directory.ResolutionApplication, kind string) {
	t.Helper()
	c, ctx := f.db.Client, f.ctx
	s := c.HcmPerSegment.Query().Order(ent.Desc("id")).FirstX(ctx)
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		update := tx.HcmPerSegment.UpdateOne(s).AddVersion(1).SetUpdatedAt(time.Now().UTC())
		switch kind {
		case "调店":
			org := tx.OrgUnit.Create().SetTenantID(f.hr.TenantID).SetCode("transfer").SetName("新店").SetStatus("ON").SaveX(ctx)
			update.SetOrgID(int64(org.ID)).SetWorksiteKey("new-store")
		case "换岗":
			update.SetPositionKey("new-post")
		// 退出同时结束工作和任职段，核对输入也改成新状态。
		case "离职":
			until := s.ValidFrom.AddDate(0, 1, 0)
			update.SetValidUntil(until)
			tx.HcmPerEmployment.UpdateOneID(s.EmploymentID).SetExitRef("exit").SetValidUntil(until).AddVersion(1).SetUpdatedAt(time.Now().UTC()).ExecX(ctx)
			q.Check.From.Jobs[0].Until, q.Check.From.Jobs[0].Active = until.Format(time.DateOnly), false
		}
		return update.Exec(ctx)
	}))
}

// addEvent29 任职未变时，核查新交接、执行以及新完成原单。
func (f entryGuard) addEvent29(r *ent.HcmRevision, job int64, kind string) {
	c, ctx := f.db.Client, f.ctx
	switch kind {
	case "新交接":
		c.HcmPerHandoff.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(r.ID).SetEmploymentID(job).SetKind("PAY").
			SetSourceItem("new").SetPeriodKey("2026-12").SetOwnerKey("other").SetInstructionKey("new").SetState("PENDING").SetPayloadRef("new").ExecX(ctx)
	case "新增执行":
		f.applied29(r, time.Now().UTC())
	case "原单":
		c.HcmPerDocket.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetCaseID(r.CaseID).SetRootCaseID(r.CaseID).
			SetRevisionID(r.ID).SetKind("TRANSFER").SetSubjectKey(*r.SubjectKey).SetCompanyKey("other").SetOrgID(int64(f.draft.Store)).
			SetOwnerMember(r.OwnerMemberID).SetOwnerBindingID(r.OwnerBindingID).SetStage("COMPLETED").SetFillMode("SELF").SetFillEpoch(1).
			SetAllowedFields([]byte("[]")).SetBasisDigest(f.draft.Registration.BodyDigest).SetForm([]byte("{}")).ExecX(ctx)
	}
}
