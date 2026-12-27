// 合并前按实际原单、双方工作和号主复验，不借用页面传来的工作范围。
package localdb

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// resolutionWork 两份真实工作和号主分别保留，初始资料和任职不迁移。
func (f entryGuard) resolutionWork(t *testing.T, person *ent.HcmPerPerson, company string) directory.ResolutionJob {
	t.Helper()
	rev := f.revision(t, company, "entry")
	require.NoError(t, f.write(func(tx *ent.Tx) error { return f.employ(tx, person, rev, company) }))
	c, ctx := f.db.Client, f.ctx
	j := c.HcmPerEmployment.Query().Order(ent.Desc("id")).FirstX(ctx)
	owner := c.HcmPerStaffOwner.Create().SetTenantID(person.TenantID).SetCompanyKey(company).SetStaffNo("Y00001").
		SetSubjectKey(person.PersonKey).SetProofKey("original").SetRevisionID(rev).SaveX(ctx)
	c.HcmPerStaffUse.Create().SetTenantID(person.TenantID).SetOriginBookID(j.OriginBookID).SetRevisionID(rev).SetCompanyKey(company).
		SetPersonID(person.ID).SetEmploymentID(j.ID).SetOwnerID(owner.ID).SetRole("WORK").SetValidFrom(j.ValidFrom).ExecX(ctx)
	return directory.ResolutionJob{ID: j.ID, Company: company, Owner: owner.ID, Active: true, From: j.ValidFrom.Format("2006-01-02")}
}

// resolutionDraft 复用已核处理人和公共参与记录，标记比较只在测试中提供。
func (f entryGuard) resolutionDraft(t *testing.T) directory.ResolutionApplication {
	t.Helper()
	c, ctx := f.db.Client, f.ctx
	a := f.draft.Registration
	rev := f.revision(t, a.Company, "resolution")
	root := c.HcmRevision.GetX(ctx, rev)
	from := f.person(rev)
	to := c.HcmPerPerson.Create().SetTenantID(root.TenantID).SetOriginBookID(a.Book).SetRevisionID(rev).SetPersonKey("target").
		SetPersonNo("second").SetDisplayName("合成姓名").SetProofRef("checked").SetState("ACTIVE").SaveX(ctx)
	// 两份档案共用一张核实单，先记录实际经办再准备原工作。
	d := c.HcmPerDocket.Create().SetTenantID(root.TenantID).SetBookID(a.Book).SetCaseID(root.CaseID).SetRootCaseID(root.CaseID).
		SetRevisionID(rev).SetKind("RESOLUTION").SetSubjectKey(from.PersonKey).SetCompanyKey(a.Company).SetOrgID(int64(f.draft.Store)).
		SetOwnerMember(int64(a.Issuer)).SetOwnerBindingID(f.draft.Binding).SetStage("DRAFT").SetFillMode("SELF").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest(a.BodyDigest).SetForm([]byte("{}")).SaveX(ctx)
	cmd := f.command("create", "operator")
	part := perstore.DocketParticipant{Docket: d, CommandID: cmd, Role: "HANDLER", Actor: flow.Actor{MemberID: a.Issuer, BindingID: f.draft.Binding, PersonKey: "operator"}}
	require.NoError(t, f.write(func(tx *ent.Tx) error { return part.Add(ctx, tx) }))
	return f.mergeCheck(t, d, from, to)
}

// mergeCheck 合成受控材料和原授权，测试不执行归并。
func (f entryGuard) mergeCheck(t *testing.T, d *ent.HcmPerDocket, from, to *ent.HcmPerPerson) directory.ResolutionApplication {
	t.Helper()
	left, right := f.resolutionWork(t, from, "company"), f.resolutionWork(t, to, "other")
	a := f.actor()
	a.Epoch = 1
	op := data.EntryOperator{Actor: a, Binding: d.OwnerBindingID, Person: "operator", At: f.draft.Registration.At}
	file := func(p *ent.HcmPerPerson, j directory.ResolutionJob) directory.ResolutionFile {
		return directory.ResolutionFile{ID: p.ID, Key: p.PersonKey, Jobs: []directory.ResolutionJob{j}, Use: "NEVER", Verified: true, Register: true, History: true}
	}
	maker := per.ProfileGrant{Actor: op.Person, Member: d.OwnerMember, Binding: op.Binding, Epoch: 1, Action: "MERGE", Authority: "full", Works: []int64{left.ID, right.ID}}
	h := &ent.HcmPerResolution{TenantID: d.TenantID, BookID: d.BookID, RevisionID: d.RevisionID, Ordinal: 1, Kind: "MERGE", TargetType: "EMPLOYMENT",
		TargetKey: "company", OldPersonID: &from.ID, NewPersonID: &to.ID, BeforeRef: "old", AfterRef: "new", ProofRef: "reference"}
	k := directory.ResolutionReview{Tenant: d.TenantID, Book: d.BookID, Kind: "MERGE", Step: "DRAFT", At: op.At,
		From: file(from, left), To: file(to, right), Maker: maker, History: []*ent.HcmPerResolution{h}}
	return directory.ResolutionApplication{Operator: op, Check: k, Guards: guards29{}, Materials: guards29{}.materials}
}

// TestPER0029Locked 原件未收时仍需两方标记。号主、人员或工作不符必须拦截。
func TestPER0029Locked(t *testing.T) {
	f := guardedEntry(t)
	q := f.resolutionDraft(t)
	check := func(v directory.ResolutionApplication) error { return f.checkSupplement29(t, v) }
	require.NoError(t, check(q))
	bad := q
	bad.Check.To.Jobs = nil
	require.ErrorIs(t, check(bad), roles.ErrConflict)
	bad = q
	// 使用独立切片构造错号主，不能污染随后验证账号换代的原申请。
	bad.Check.From.Jobs = append([]directory.ResolutionJob{}, q.Check.From.Jobs...)
	bad.Check.From.Jobs[0].Owner++
	require.ErrorIs(t, check(bad), roles.ErrConflict)
	q.Operator.Actor.Epoch++
	require.ErrorIs(t, check(q), roles.ErrForbidden)
	require.Zero(t, f.db.Client.HcmPerResolution.Query().CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}

// checkSupplement29 资料不齐时只能补证，权限及范围不符则返回原错误。
func (f entryGuard) checkSupplement29(t *testing.T, v directory.ResolutionApplication) error {
	t.Helper()
	return f.write(func(tx *ent.Tx) error {
		plan, err := v.Evaluate(f.ctx, tx)
		if err == nil {
			require.Equal(t, "SUPPLEMENT", plan.State)
		}
		return err
	})
}

// TestPER0029CurrentProof 任一方仍可查看时必须接公共原件核看，未核不使用输入中的已看标志。
func TestPER0029CurrentProof(t *testing.T) {
	f := guardedEntry(t)
	q := f.resolutionDraft(t)
	q.Check.From.Use = "AVAILABLE"
	q.Check.From.Viewed = true
	q.Check.From.Authorized = true
	q.Check.From.Document = 12
	// 即使传入已核看标志，未接入公共展示记录也不能通过。
	run := func(tx *ent.Tx) error {
		_, err := q.Evaluate(f.ctx, tx)
		return err
	}
	require.ErrorIs(t, f.write(run), roles.ErrForbidden)
	raw := []byte("synthetic")
	q.Raw = raw
	q.Operator.Actor.Epoch++
	require.Error(t, f.write(run))
	require.Equal(t, make([]byte, len(raw)), raw)
}

// TestPER0029CurrentSubmitter 实际修订 PENDING 与业务在审对应，换提交授权只能转交。
func TestPER0029CurrentSubmitter(t *testing.T) {
	f := guardedEntry(t)
	q := f.resolutionDraft(t)
	f.enterResolution(t, &q)
	check := func(want string) {
		require.NoError(t, f.write(func(tx *ent.Tx) error {
			plan, err := q.Evaluate(f.ctx, tx)
			if err == nil {
				require.Equal(t, want, plan.State)
			}
			return err
		}))
	}
	// 对比原提交授权仍有效和已变更时的办理去向。
	check("RETURN")
	q.Check.Maker.Authority = "different"
	check("TRANSFER")
	verifyEntryGuard(t, f.db)
}

// enterResolution 使用合成审批规则和公共参与行，只模拟本批之前的提交结果。
func (f entryGuard) enterResolution(t *testing.T, q *directory.ResolutionApplication) {
	t.Helper()
	c, ctx := f.db.Client, f.ctx
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	at := q.Operator.At
	rule := c.HcmFlowRule.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRuleKey("resolution").SetCompanyKey(d.CompanyKey).
		SetBusinessCode("PER").SetFormKey("resolution").SetRevisionNo(1).SetValidFrom(at.AddDate(-1, 0, 0)).SetValidUntil(at.AddDate(1, 0, 0)).
		SetScopeSpec([]byte("{}")).SetNodes([]byte("[{}]")).SetPublishedBy(d.OwnerMember).SaveX(ctx)
	// 审批中的当前步骤和实际提交人须与原授权凭据一致。
	c.HcmRevision.UpdateOneID(d.RevisionID).SetSubmittedAt(at).SetSnapshot([]byte("{}")).SetFlowRuleID(rule.ID).
		SetSubmitterBindingID(d.OwnerBindingID).SetAcceptNo("submitted").SetApprovalState("PENDING").SetCurrentStep(1).AddVersion(1).ExecX(ctx)
	d = c.HcmPerDocket.UpdateOne(d).SetStage("APPROVING").AddVersion(1).SaveX(ctx)
	f.freezeMaker(t, d, q.Check.Maker)
	member, binding := f.checker()
	b := c.HcmPersonBinding.GetX(ctx, binding)
	q.Operator.Actor.UserID = uint32(b.UserID)
	q.Operator.Actor.MembershipID = uint32(member)
	q.Operator.Binding, q.Operator.Person = binding, b.PersonKey
	q.Check.Step = "APPROVING"
	q.Check.Approver = per.ProfileGrant{Actor: b.PersonKey, Member: member, Binding: binding, Epoch: b.Version, Action: "APPROVE_MERGE", Authority: "independent", Works: q.Check.Maker.Works}
}

// freezeMaker 与原提交一并保留冻结授权，不能在换人后回填。
func (f entryGuard) freezeMaker(t *testing.T, d *ent.HcmPerDocket, g per.ProfileGrant) {
	t.Helper()
	cmd := f.command("PER_SUBMIT", g.Actor)
	part := perstore.DocketParticipant{Docket: d, CommandID: cmd, Role: "SUBMITTER", Actor: flow.Actor{MemberID: uint32(g.Member), BindingID: g.Binding, PersonKey: g.Actor}}
	key := per.ApprovalKey{Tenant: d.TenantID, Book: d.BookID, Revision: d.RevisionID, Kind: "MERGE"}
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		if err := part.Add(f.ctx, tx); err != nil {
			return err
		}
		archive := directory.ProfileArchive{Ctx: f.ctx, Tx: tx}
		return archive.Freeze(key, cmd, g)
	}))
}

// TestPER0029LockedMarkers 在原件确实未收且两份历史均已核实时比较双方标记，不写入临时输入。
func TestPER0029LockedMarkers(t *testing.T) {
	f := guardedEntry(t)
	q := f.resolutionDraft(t)
	q.Raw = []byte("synthetic")
	compared := map[int64]bool{}
	q.Compare = func(id int64, value []byte) string {
		compared[id] = len(value) > 0 && value[0] != 0
		return "MATCH"
	}
	// 两方比较后仍不能由核实命令直接写归属。
	plan := f.readPlan29(t, q)
	require.Equal(t, "READY", plan.State)
	require.True(t, plan.RevokeAccess && plan.CorrectionOnly && plan.MissingID)
	require.Equal(t, map[int64]bool{q.Check.From.ID: true, q.Check.To.ID: true}, compared)
	require.Equal(t, make([]byte, len(q.Raw)), q.Raw)
	require.Zero(t, f.db.Client.HcmPerResolution.Query().CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}

// readPlan29 只读本次核实计划，不另启执行。
func (f entryGuard) readPlan29(t *testing.T, q directory.ResolutionApplication) directory.ResolutionPlan {
	t.Helper()
	var plan directory.ResolutionPlan
	err := f.write(func(tx *ent.Tx) error {
		var err error
		plan, err = q.Evaluate(f.ctx, tx)
		return err
	})
	require.NoError(t, err)
	return plan
}
