// 用绑定、办理历史及实际转授权检验核卡回避。
package localdb

import (
	"context"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/service"
)

// cardDocket 换卡与入职分属两张原单，不能从入职单借经办历史。
func (f entryGuard) cardDocket(t *testing.T, in data.CardCommand) {
	t.Helper()
	c, ctx := f.db.Client, f.ctx
	a := f.draft.Registration
	r := c.HcmRevision.GetX(ctx, *in.Adoption.Revision)
	d := c.HcmPerDocket.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetCaseID(r.CaseID).SetRootCaseID(r.CaseID).
		SetRevisionID(r.ID).SetKind("CARD").SetSubjectKey(*r.SubjectKey).SetCompanyKey(a.Company).SetOrgID(int64(f.draft.Store)).
		SetOwnerMember(int64(a.Issuer)).SetOwnerBindingID(f.draft.Binding).SetStage("VERIFY").SetFillMode("SELF").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest(a.BodyDigest).SetForm([]byte("{}")).SaveX(ctx)
	// 与正式提交流程一致，先占用本次换卡再登记参与人。
	require.NoError(t, f.write(func(tx *ent.Tx) error { return perstore.ReserveDocket(ctx, tx, d) }))
	// 当前提交人仍是原经办，待核人为另一名成员。
	actor := flow.Actor{MemberID: a.Issuer, BindingID: f.draft.Binding, PersonKey: "operator"}
	f.cardParty(t, perstore.DocketParticipant{Docket: d, Actor: actor, Role: "HANDLER"})
	f.cardParty(t, perstore.DocketParticipant{Docket: d, Actor: actor, Role: "SUBMITTER"})
}

// cardParty 通过公共参与接口写入当时核准的身份及委托。
func (f entryGuard) cardParty(t *testing.T, p perstore.DocketParticipant) {
	t.Helper()
	p.CommandID = f.command(p.Role, p.Actor.PersonKey)
	require.NoError(t, f.write(func(tx *ent.Tx) error { return p.Add(f.ctx, tx) }))
}

// TestPER0027PastHandler 本次提交者另有其人，早先经办本人不能去核这张卡。
func TestPER0027PastHandler(t *testing.T) {
	f := issuedGuard(t)
	q := f.cardRequest(t)
	c, ctx := f.db.Client, f.ctx
	d := c.HcmPerDocket.Query().Order(ent.Desc("id")).FirstX(ctx)
	k := q.Command.Claim
	h := flow.Actor{MemberID: uint32(k.Member), BindingID: k.Binding, PersonKey: k.Actor}
	f.cardParty(t, perstore.DocketParticipant{Docket: d, Actor: h, Role: "HANDLER"})
	// 后来的接手人已成为当前经办，原提交身份不变。
	require.NotEqual(t, d.OwnerBindingID, k.Binding)
	require.Error(t, f.write(func(tx *ent.Tx) error { return q.Confirm(ctx, tx) }))
	require.Nil(t, c.HcmPerProfile.Query().OnlyX(ctx).ActiveUntil)
	require.Equal(t, "PENDING", c.HcmPerReview.GetX(ctx, k.ID).State)
}

// TestPER0027ExclusionGeneration 核对人变为本人、当前或历史经办及其委托人时都应重派。
func TestPER0027ExclusionGeneration(t *testing.T) {
	for _, kind := range []string{"本人", "当前", "历任", "委托"} {
		t.Run(kind, func(t *testing.T) {
			f := issuedGuard(t)
			q := f.cardRequest(t)
			f.exclude27(t, q, kind)
			// 失效旧凭据之前不能先提交核对结论。
			require.Error(t, f.write(func(tx *ent.Tx) error { return q.Confirm(f.ctx, tx) }))
			f.assertReassigned27(t, q)
		})
	}
}

// exclude27 使用实际归并、接手、历任和代理记录，不向核对服务提交回避标记。
func (f entryGuard) exclude27(t *testing.T, q service.CardApplication, kind string) {
	t.Helper()
	c, ctx := f.db.Client, f.ctx
	d := c.HcmPerDocket.Query().Order(ent.Desc("id")).FirstX(ctx)
	k := q.Command.Claim
	h := flow.Actor{MemberID: uint32(k.Member), BindingID: k.Binding, PersonKey: k.Actor}
	switch kind {
	case "本人":
		c.HcmPerPerson.Create().SetTenantID(d.TenantID).SetOriginBookID(d.BookID).SetRevisionID(d.RevisionID).
			SetPersonKey(h.PersonKey).SetCanonicalID(q.Command.Adoption.Person).SetPersonNo("alias").SetDisplayName("核实别名").
			SetProofRef("verified").SetState("MERGED").ExecX(ctx)
	// 接手后的当前经办与仅在历史中出现的经办分别造数。
	case "当前":
		d = c.HcmPerDocket.UpdateOne(d).SetOwnerMember(k.Member).SetOwnerBindingID(k.Binding).AddOwnerEpoch(1).AddVersion(1).SaveX(ctx)
		f.cardParty(t, perstore.DocketParticipant{Docket: d, Role: "TAKEOVER", Actor: h})
	case "历任":
		f.cardParty(t, perstore.DocketParticipant{Docket: d, Role: "HANDLER", Actor: h})
	case "委托":
		owner := flow.Actor{MemberID: f.hr.MembershipID, BindingID: f.draft.Binding, PersonKey: "operator"}
		f.cardParty(t, perstore.DocketParticipant{Docket: d, Role: "TAKEOVER", Actor: owner, Principal: h.PersonKey})
	}
}

// assertReassigned27 必须收旧代全部来源、清除核看引用并保留旧卡，迟到请求一律失败。
func (f entryGuard) assertReassigned27(t *testing.T, q service.CardApplication) {
	t.Helper()
	c, ctx := f.db.Client, f.ctx
	k := q.Command.Claim
	c.HcmPerReview.UpdateOneID(k.ID).SetPhotoState("VIEWED").SetProofID(k.Proof).ExecX(ctx)
	run := func(tx *ent.Tx) error { return q.Reassess(ctx, tx) }
	require.NoError(t, f.write(run))
	row := c.HcmPerReview.GetX(ctx, k.ID)
	require.Equal(t, "BLOCKED", row.State)
	require.Equal(t, k.Generation+1, row.Generation)
	require.Nil(t, row.ProofID)
	require.Nil(t, row.PhotoState)
	// 原证明留档，不能用旧代次重新确认或重复撤回。
	require.NotNil(t, c.HcmPerTaskPool.GetX(ctx, q.Source.Pool).ClosedAt)
	require.Nil(t, c.HcmPerProfile.Query().OnlyX(ctx).ActiveUntil)
	require.Error(t, f.write(run))
	require.Error(t, f.write(func(tx *ent.Tx) error { return q.Confirm(ctx, tx) }))
	verifyEntryGuard(t, f.db)
}

// cardProof27 只在用例里提供本次核卡重读结果与撤销结果。
type cardProof27 struct {
	check  service.CardCheck // 受控模拟资料
	revoke error             // 同代回收故障
}

// ReadCard 在实际原单事务确认准用的证明键。
func (p cardProof27) ReadCard(ctx context.Context, tx *ent.Tx, k service.CardReviewKey) (service.CardCheck, error) {
	if k.Pool <= 0 || k.Generation <= 0 || k.Revision != p.check.Frozen.Scope.Revision {
		return service.CardCheck{}, roles.ErrConflict
	}
	return p.check, nil
}

// RevokeCard 旧池关闭后才能在同一事务回收展示授权。
func (p cardProof27) RevokeCard(ctx context.Context, tx *ent.Tx, k service.CardReviewKey) error {
	row, err := tx.HcmPerTaskPool.Get(ctx, k.Pool)
	if err != nil {
		return err
	}
	if row.ClosedAt == nil || row.Generation != k.Generation {
		return roles.ErrConflict
	}
	return p.revoke
}

// TestPER0027MissingChecks 未接核卡或撤权失败均不能越过凭据边界。
func TestPER0027MissingChecks(t *testing.T) {
	f := issuedGuard(t)
	q := f.cardRequest(t)
	p := q.Checks.(cardProof27)
	q.Checks = nil
	require.ErrorIs(t, f.write(func(tx *ent.Tx) error { return q.Confirm(f.ctx, tx) }), data.ErrPERDependency)
	f.exclude27(t, q, "历任")
	require.ErrorIs(t, f.write(func(tx *ent.Tx) error { return q.Reassess(f.ctx, tx) }), data.ErrPERDependency)
	// 回收失败必须连同旧池关闭、升代一起回滚。
	p.revoke = data.ErrPERDependency
	q.Checks = p
	require.ErrorIs(t, f.write(func(tx *ent.Tx) error { return q.Reassess(f.ctx, tx) }), data.ErrPERDependency)
	require.Nil(t, f.db.Client.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool).ClosedAt)
	require.Equal(t, "PENDING", f.db.Client.HcmPerReview.Query().OnlyX(f.ctx).State)
}

// TestPER0027Admission 候选入池也必须排除核对人的委托方和历史经办。
func TestPER0027Admission(t *testing.T) {
	f := issuedGuard(t)
	q := f.cardRequest(t)
	g := q.Checks.(cardProof27).check.Checker
	delegated := g
	delegated.Principal, delegated.PrincipalWorks = "operator", g.Works
	delegated.Delegation = per.ProfileDelegation{ID: 1, Binding: f.draft.Binding, Member: int64(f.hr.MembershipID), Epoch: 1, Authority: "maker"}
	// 同一锁内对比独立候选和代表历任经办的受托候选。
	filter := func(tx *ent.Tx) error {
		out, err := q.Candidates(f.ctx, tx, []per.ProfileGrant{g, delegated})
		if err == nil {
			require.Equal(t, []per.ProfileGrant{g}, out)
		}
		return err
	}
	require.NoError(t, f.write(filter))
	f.exclude27(t, q, "历任")
	require.NoError(t, f.write(func(tx *ent.Tx) error {
		out, err := q.Candidates(f.ctx, tx, []per.ProfileGrant{g})
		require.Empty(t, out)
		return err
	}))
}

// TestPER0027BeforeView 原核对人尚未核看即落入回避范围，同样必须换代。
func TestPER0027BeforeView(t *testing.T) {
	f := issuedGuard(t)
	q := f.cardRequest(t)
	f.exclude27(t, q, "历任")
	q.Command.Claim.Proof = 0
	// 没有核看不能确认，但不能阻止回收旧池。
	require.Error(t, f.write(func(tx *ent.Tx) error { return q.Confirm(f.ctx, tx) }))
	require.NoError(t, f.write(func(tx *ent.Tx) error { return q.Reassess(f.ctx, tx) }))
	require.NotNil(t, f.db.Client.HcmPerTaskPool.GetX(f.ctx, q.Source.Pool).ClosedAt)
	require.Equal(t, "BLOCKED", f.db.Client.HcmPerReview.GetX(f.ctx, q.Command.Claim.ID).State)
}
