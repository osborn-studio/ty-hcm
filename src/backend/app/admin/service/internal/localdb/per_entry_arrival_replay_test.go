// 原命令只读回当时的实到和亲验，换版或办结之后不得借重试新写。
package localdb

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/roles"
)

// recordedArrival 在真实保护目录内提交一条首次实到。
func recordedArrival(t *testing.T) (entryGuard, data.ArrivalWrite, *ent.HcmPerArrival) {
	t.Helper()
	f := issuedGuard(t)
	q := f.arrivalDraft(t)
	row, err := f.arrive(q)
	require.NoError(t, err)
	return f, q, row
}

// replaceApproval 用同一原单的后继批准修订切换办理稿，保留旧事实及命令。
func (f entryGuard) replaceApproval(t *testing.T) *ent.HcmPerDocket {
	t.Helper()
	ctx, c := f.ctx, f.db.Client
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	old := c.HcmRevision.GetX(ctx, d.RevisionID)
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	r := tx.HcmRevision.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetCaseID(d.CaseID).SetRevisionNo(old.RevisionNo + 1).SetPreviousID(old.ID).
		SetOwnerMemberID(d.OwnerMember).SetOwnerBindingID(d.OwnerBindingID).SetSubjectKey(d.SubjectKey).SetFormKey("entry").SetFormVersion("1").
		SetPayload(old.Payload).SetSnapshot(old.Snapshot).SetFlowRuleID(*old.FlowRuleID).SetSubmitterBindingID(d.OwnerBindingID).SetAcceptNo("approved-next").
		SetSubmittedAt(*old.DecidedAt).SetApprovalState("APPROVED").SetDecidedAt(old.DecidedAt.Add(time.Minute)).SaveX(ctx)
	// 原单和办理稿必须在同一事务切到新修订。
	tx.HcmCase.UpdateOneID(d.CaseID).SetCurrentNo(r.RevisionNo).AddVersion(1).ExecX(ctx)
	tx.HcmPerDocket.UpdateOne(d).SetRevisionID(r.ID).AddVersion(1).ExecX(ctx)
	require.NoError(t, tx.Commit())
	return c.HcmPerDocket.GetX(ctx, d.ID)
}

// TestPER0042ReplayRevision 当前修订换版后旧命令仍能取回同一事实。
func TestPER0042ReplayRevision(t *testing.T) {
	f, q, first := recordedArrival(t)
	current := f.replaceApproval(t)
	require.NotEqual(t, q.Revision, current.RevisionID)
	q.At = q.At.Add(time.Hour)
	row, err := f.arrive(q)
	require.NoError(t, err)
	require.Equal(t, first.ID, row.ID)
	require.Equal(t, first.RevisionID, row.RevisionID)
	require.True(t, first.CreatedAt.Equal(row.CreatedAt))
	// 读回不影响新修订或办理稿版本。
	require.Equal(t, current.Version, f.db.Client.HcmPerDocket.GetX(f.ctx, current.ID).Version)
	require.Equal(t, 1, f.db.Client.HcmPerArrival.Query().CountX(f.ctx))
	verifyEntryGuard(t, f.db)
}

// TestPER0042ReplayCompleted 办结后同一命令分别取回报到与亲验，两条事实互不替代。
func TestPER0042ReplayCompleted(t *testing.T) {
	f, q, first := recordedArrival(t)
	v := q
	v.Source, v.Expected = 42, q.Expected+1
	v.Inspection = &data.ArrivalVisit{ID: first.ID, Episode: first.EpisodeKey, Edition: first.FactNo, At: q.At}
	inspection, err := f.arrive(v)
	require.NoError(t, err)
	c, ctx := f.db.Client, f.ctx
	done := c.HcmPerDocket.Query().OnlyX(ctx).Update().SetStage("COMPLETED").AddVersion(1).SaveX(ctx)
	// 同命令按事实类型回读，不能重启已结束的流程。
	report, err := f.arrive(q)
	require.NoError(t, err)
	require.Equal(t, first.ID, report.ID)
	again, err := f.arrive(v)
	require.NoError(t, err)
	require.Equal(t, inspection.ID, again.ID)
	require.Equal(t, done.Version, c.HcmPerDocket.GetX(ctx, done.ID).Version)
	require.Equal(t, 2, c.HcmPerArrival.Query().CountX(ctx))
}

// TestPER0042ReplayDifferent 换版不掩盖同一命令的事实或依据冲突。
func TestPER0042ReplayDifferent(t *testing.T) {
	f, q, _ := recordedArrival(t)
	current := f.replaceApproval(t)
	for _, edit := range []func(*data.ArrivalWrite){
		func(w *data.ArrivalWrite) { w.Actual = "2028-02-23" },
		func(w *data.ArrivalWrite) { w.Source++ },
		func(w *data.ArrivalWrite) { w.Basis = strings.Repeat("f", 64) },
		func(w *data.ArrivalWrite) { w.Revision = current.RevisionID },
	} {
		// 必须识别为异义命令，不应先因原修订过期报找不到。
		w := q
		edit(&w)
		row, err := f.arrive(w)
		require.ErrorIs(t, err, roles.ErrConflict)
		require.Nil(t, row)
	}
	require.Equal(t, 1, f.db.Client.HcmPerArrival.Query().CountX(f.ctx))
}

// TestPER0042ReplayDenied 原人同绑定也要核实当下的查看资格。
func TestPER0042ReplayDenied(t *testing.T) {
	f, q, _ := recordedArrival(t)
	c, ctx := f.db.Client, f.ctx
	c.Membership.UpdateOneID(f.hr.MembershipID).SetStatus(membership.StatusDisabled).ExecX(ctx)
	row, err := f.arrive(q)
	require.ErrorIs(t, err, roles.ErrForbidden)
	require.Nil(t, row)
	require.Equal(t, 1, c.HcmPerArrival.Query().CountX(ctx))
}

// TestPER0042ReplayFresh 新命令即使拿到新版本，也不能凭旧批准补写亲验。
func TestPER0042ReplayFresh(t *testing.T) {
	f, q, first := recordedArrival(t)
	current := f.replaceApproval(t)
	q.Command, q.Source, q.Expected = f.command("new-inspection", q.Actor), 47, current.Version
	q.Inspection = &data.ArrivalVisit{ID: first.ID, Episode: first.EpisodeKey, Edition: first.FactNo, At: q.At}
	row, err := f.arrive(q)
	require.Error(t, err)
	require.Nil(t, row)
	// 即使切到新修订也不得借用旧修订的亲验依据。
	q.Revision = current.RevisionID
	row, err = f.arrive(q)
	require.Error(t, err)
	require.Nil(t, row)
	require.Equal(t, 1, f.db.Client.HcmPerArrival.Query().CountX(f.ctx))
}

// TestPER0042ReplayView 成员与绑定未变，失去原单查看权或无法复验时也不能读回。
func TestPER0042ReplayView(t *testing.T) {
	f, q, _ := recordedArrival(t)
	f.replaceApproval(t)
	q.CheckView = nil
	row, err := f.arrive(q)
	require.ErrorIs(t, err, roles.ErrForbidden)
	require.Nil(t, row)
	// 权限以本次查询为准，不能因原命令有结果而沿用先前资格。
	q.CheckView = func(_ context.Context, _ *ent.Tx, d *ent.HcmPerDocket) error {
		require.Equal(t, q.Case, d.CaseID)
		require.NotEqual(t, q.Revision, d.RevisionID)
		return roles.ErrForbidden
	}
	row, err = f.arrive(q)
	require.ErrorIs(t, err, roles.ErrForbidden)
	require.Nil(t, row)
}

// TestPER0042ReplayScope 已知命令号也不能越过原单范围或使用失效绑定。
func TestPER0042ReplayScope(t *testing.T) {
	f, q, _ := recordedArrival(t)
	for _, change := range []func(*data.ArrivalWrite){
		func(w *data.ArrivalWrite) { w.Tenant++ }, func(w *data.ArrivalWrite) { w.Book++ },
		func(w *data.ArrivalWrite) { w.Case++ }, func(w *data.ArrivalWrite) { w.Store++ },
		func(w *data.ArrivalWrite) { w.Company = "other" }, func(w *data.ArrivalWrite) { w.Subject = "other" },
	} {
		bad := q
		change(&bad)
		row, err := f.arrive(bad)
		require.Error(t, err)
		require.Nil(t, row)
	}
	// 结束原绑定后即使其他条件仍满足也不能回放。
	f.db.Client.HcmPersonBinding.UpdateOneID(q.Binding).SetEndedAt(q.At.Add(time.Minute)).ExecX(f.ctx)
	row, err := f.arrive(q)
	require.ErrorIs(t, err, roles.ErrForbidden)
	require.Nil(t, row)
}

// arrivalView 用当前成员和办理范围模拟授权端，不从首次到岗的成功记录推断查看权。
func (f entryGuard) arrivalView(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) error {
	r := f.draft.Registration
	if d.TenantID != int64(r.Tenant) || d.BookID != r.Book || d.CompanyKey != r.Company || d.OrgID != int64(f.draft.Store) || d.SubjectKey != r.Subject {
		return roles.ErrForbidden
	}
	ok, err := tx.Membership.Query().Where(membership.ID(f.hr.MembershipID), membership.TenantID(r.Tenant),
		membership.UserID(f.hr.UserID), membership.StatusEQ(membership.StatusActive), membership.DeletedAtIsNil()).Exist(ctx)
	if err == nil && !ok {
		return roles.ErrForbidden
	}
	return err
}

// TestPER0042ReplayParallel 两个独立事务同时发送同一命令，只生成一条实到，双方取得同一编号。
func TestPER0042ReplayParallel(t *testing.T) {
	f := issuedGuard(t)
	q := f.arrivalDraft(t)
	ids := make(chan int64, 2)
	run := func(tx *ent.Tx) error {
		row, err := data.AppendArrival(f.ctx, tx, q)
		if err == nil {
			ids <- row.ID
		}
		return err
	}
	// 第二笔不能以旧版本冲突代替原命令回读。
	a, b := f.twoTransactions(t, run, run)
	require.NoError(t, a)
	require.NoError(t, b)
	id := f.db.Client.HcmPerArrival.Query().OnlyX(f.ctx).ID
	require.Equal(t, id, <-ids)
	require.Equal(t, id, <-ids)
}

// TestPER0042DisabledWriter 已失效的原经办即使仍保留历史绑定也不能写新报到。
func TestPER0042DisabledWriter(t *testing.T) {
	f := issuedGuard(t)
	q := f.arrivalDraft(t)
	f.db.Client.Membership.UpdateOneID(f.hr.MembershipID).SetStatus(membership.StatusDisabled).ExecX(f.ctx)
	row, err := f.arrive(q)
	require.ErrorIs(t, err, roles.ErrForbidden)
	require.Nil(t, row)
	require.Zero(t, f.db.Client.HcmPerArrival.Query().CountX(f.ctx))
}
