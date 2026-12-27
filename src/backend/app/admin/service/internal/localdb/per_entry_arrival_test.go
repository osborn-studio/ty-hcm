// 真实报到与亲验独立落库，不能被后续改期失败或工号受阻抹去。
package localdb

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// arrivalDraft 合成已批准的当前修订与计划日，只模拟上游批准结果。
func (f entryGuard) arrivalDraft(t *testing.T) data.ArrivalWrite {
	t.Helper()
	c, ctx := f.db.Client, f.ctx
	d := c.HcmPerDocket.Query().OnlyX(ctx)
	at := time.Date(2028, 2, 24, 16, 0, 0, 0, time.UTC)
	rule := c.HcmFlowRule.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRuleKey("entry").SetCompanyKey(d.CompanyKey).SetBusinessCode("PER").
		SetFormKey("entry").SetRevisionNo(1).SetValidFrom(at.AddDate(-1, 0, 0)).SetValidUntil(at.AddDate(1, 0, 0)).SetScopeSpec([]byte("{}")).
		SetNodes([]byte("[{}]")).SetPublishedBy(d.OwnerMember).SaveX(ctx)
	// 用真实外键建立核准修订，不调用或复制审批实现。
	c.HcmRevision.UpdateOneID(d.RevisionID).SetSubmittedAt(at.Add(-time.Hour)).SetSnapshot([]byte("{}")).SetFlowRuleID(rule.ID).
		SetSubmitterBindingID(d.OwnerBindingID).SetAcceptNo("accepted").SetApprovalState("APPROVED").SetDecidedAt(at).AddVersion(1).ExecX(ctx)
	d = c.HcmPerDocket.UpdateOne(d).SetStage("PENDING_ARRIVAL").ClearWriterRef().AddVersion(1).SaveX(ctx)
	session := f.actor()
	session.Epoch = 1
	return data.ArrivalWrite{Session: session, Tenant: d.TenantID, Book: d.BookID, Company: d.CompanyKey, Store: d.OrgID, Subject: d.SubjectKey, Case: d.CaseID, Revision: d.RevisionID,
		Expected: d.Version, Member: d.OwnerMember, Binding: d.OwnerBindingID, Actor: "operator", Command: f.command("arrive", "operator"), Source: 31,
		Actual: "2028-02-24", Zone: "Asia/Shanghai", At: at.Add(time.Hour), Basis: d.BasisDigest, CheckView: f.arrivalView}
}

// arrive 单独提交报到或亲验，后续流程另起事务。
func (f entryGuard) arrive(q data.ArrivalWrite) (*ent.HcmPerArrival, error) {
	var row *ent.HcmPerArrival
	err := f.write(func(tx *ent.Tx) error {
		var err error
		row, err = data.AppendArrival(f.ctx, tx, q)
		return err
	})
	return row, err
}

// TestPER0042GuardedArrival 早于计划入职，真实日期、登记时刻及亲验时刻分别落账。
func TestPER0042GuardedArrival(t *testing.T) {
	f := issuedGuard(t)
	q := f.arrivalDraft(t)
	row, err := f.arrive(q)
	require.NoError(t, err)
	require.Equal(t, "PRESENT", row.Kind)
	require.Equal(t, q.Actual, row.ActualDay.Format(time.DateOnly))
	require.Equal(t, int64(1), row.FactNo)
	require.NotEmpty(t, row.EpisodeKey)
	require.True(t, row.CreatedAt.Equal(q.At))
	// 同命令只回读同一条，改内容不放行。
	again, err := f.arrive(q)
	require.NoError(t, err)
	require.Equal(t, row.ID, again.ID)
	bad := q
	bad.Actual = "2028-02-23"
	_, err = f.arrive(bad)
	require.Error(t, err)
	f.inspection(t, q, row)
}

// inspection 亲验只对当前同一次报到有效，不能改原日或其他执行。
func (f entryGuard) inspection(t *testing.T, q data.ArrivalWrite, row *ent.HcmPerArrival) {
	t.Helper()
	q.Command, q.Source, q.Expected = f.command("inspect", "operator"), 32, q.Expected+1
	q.Inspection = &data.ArrivalVisit{ID: row.ID, Edition: row.FactNo, Episode: row.EpisodeKey, At: q.At.Add(-time.Minute)}
	item, err := f.arrive(q)
	require.NoError(t, err)
	require.Equal(t, "INSPECT", item.Kind)
	require.Equal(t, row.ID, *item.PriorID)
	require.Equal(t, row.EpisodeKey, item.EpisodeKey)
	require.True(t, item.InspectedAt.Equal(q.Inspection.At))
	// 不写改期、新执行、任何一份主职或预留。
	c, ctx := f.db.Client, f.ctx
	require.Equal(t, 2, c.HcmPerArrival.Query().CountX(ctx))
	require.Equal(t, "2028-02-29", c.HcmPerDocket.Query().OnlyX(ctx).EffectiveOn.Format(time.DateOnly))
	require.Zero(t, c.HcmPerEmployment.Query().CountX(ctx))
	require.Zero(t, c.HcmPerSeat.Query().CountX(ctx))
	verifyEntryGuard(t, f.db)
}

// TestPER0042GuardedAttempts 跨单、未核准日期、错误来源与亲验越界不能留下半条事实。
func TestPER0042GuardedAttempts(t *testing.T) {
	f := issuedGuard(t)
	q := f.arrivalDraft(t)
	for _, change := range []func(*data.ArrivalWrite){
		func(v *data.ArrivalWrite) { v.Revision++ }, func(v *data.ArrivalWrite) { v.Store++ }, func(v *data.ArrivalWrite) { v.Source = 0 },
		func(v *data.ArrivalWrite) { v.Subject = "other" }, func(v *data.ArrivalWrite) { v.Expected++ }, func(v *data.ArrivalWrite) { v.Zone = "Local" },
		func(v *data.ArrivalWrite) { v.Actual = "2028-02-26" }, func(v *data.ArrivalWrite) { v.Actual = "2028-02-30" },
	} {
		bad := q
		change(&bad)
		_, err := f.arrive(bad)
		require.Error(t, err)
	}
	// 先保存真实事实，随后非法亲验不准影响原记录。
	require.Zero(t, f.db.Client.HcmPerArrival.Query().CountX(f.ctx))
	row, err := f.arrive(q)
	require.NoError(t, err)
	f.rejectStaleVisit(t, q, row)
}

// rejectStaleVisit 只接受当天或更晚的实际亲验，核实原条编号、版本和永久键。
func (f entryGuard) rejectStaleVisit(t *testing.T, q data.ArrivalWrite, row *ent.HcmPerArrival) {
	t.Helper()
	q.Command, q.Expected = f.command("inspect", "operator"), q.Expected+1
	for _, change := range []func(*data.ArrivalVisit){
		func(s *data.ArrivalVisit) { s.Episode = "other" }, func(s *data.ArrivalVisit) { s.ID++ }, func(s *data.ArrivalVisit) { s.Edition++ },
		func(s *data.ArrivalVisit) { s.At = q.At.Add(time.Minute) }, func(s *data.ArrivalVisit) { s.At = q.At.Add(-48 * time.Hour) },
	} {
		q.Inspection = &data.ArrivalVisit{ID: row.ID, Edition: row.FactNo, Episode: row.EpisodeKey, At: q.At}
		change(q.Inspection)
		_, err := f.arrive(q)
		require.Error(t, err)
	}
	require.Equal(t, 1, f.db.Client.HcmPerArrival.Query().CountX(f.ctx))
}

// TestPER0042GuardedReporter 本人不得替门店留实到证据，也不许用他人的绑定冒充查验人。
func TestPER0042GuardedReporter(t *testing.T) {
	f := issuedGuard(t)
	w := f.activeForm(t)
	q := f.arrivalDraft(t)
	for _, change := range []func(*data.ArrivalWrite){
		func(v *data.ArrivalWrite) {
			v.Member, v.Binding, v.Actor = int64(w.Session.Member), w.Session.Binding, v.Subject
		},
		func(v *data.ArrivalWrite) { v.Principal = v.Subject }, func(v *data.ArrivalWrite) { v.Actor = "other" },
	} {
		// 由有效的实际绑定核对，不能只比较输入的自然人文字。
		bad := q
		change(&bad)
		_, err := f.arrive(bad)
		require.Error(t, err)
	}
	require.Zero(t, f.db.Client.HcmPerArrival.Query().CountX(f.ctx))
}

// TestPER0042SecondEpisode 另一个请求即使取得新版本也不能重建报到或换实际日期。
func TestPER0042SecondEpisode(t *testing.T) {
	f := issuedGuard(t)
	q := f.arrivalDraft(t)
	first, err := f.arrive(q)
	require.NoError(t, err)
	q.Command, q.Expected = f.command("another", "operator"), q.Expected+1
	_, err = f.arrive(q)
	require.ErrorIs(t, err, roles.ErrConflict)
	q.Source, q.Actual = 41, "2028-02-23"
	_, err = f.arrive(q)
	require.ErrorIs(t, err, roles.ErrConflict)
	require.Equal(t, first.EpisodeKey, f.db.Client.HcmPerArrival.Query().OnlyX(f.ctx).EpisodeKey)
}

// TestPER0042EarlyVisit 计划二十六日，二十四日实际到岗，二十五日补记与查验。
func TestPER0042EarlyVisit(t *testing.T) {
	f := guardedEntry(t)
	f.draft.Start = "2028-02-26"
	_, err := f.issue()
	require.NoError(t, err)
	w := f.arrivalDraft(t)
	first, err := f.arrive(w)
	require.NoError(t, err)
	w.Source, w.Expected, w.Command = 42, w.Expected+1, f.command("onsite", w.Actor)
	w.Inspection = &data.ArrivalVisit{ID: first.ID, Episode: first.EpisodeKey, Edition: first.FactNo, At: w.At}
	// 亲验同一指令回读，计划日和真实日均不被亲验日覆盖。
	proof, err := f.arrive(w)
	require.NoError(t, err)
	again, err := f.arrive(w)
	require.NoError(t, err)
	require.Equal(t, proof.ID, again.ID)
	require.Equal(t, "2028-02-24", again.ActualDay.Format(time.DateOnly))
	require.Equal(t, "2028-02-26", f.db.Client.HcmPerDocket.Query().OnlyX(f.ctx).EffectiveOn.Format(time.DateOnly))
}

// TestPER0042GuardedRace 同一版的不同命令只产生一条事实。
func TestPER0042GuardedRace(t *testing.T) {
	f := issuedGuard(t)
	q := f.arrivalDraft(t)
	loser := f.compete(t, func(tx *ent.Tx, id int64) error {
		v := q
		v.Command = id
		_, err := data.AppendArrival(f.ctx, tx, v)
		return err
	}, q.Actor)
	require.ErrorIs(t, loser, roles.ErrConflict)
	require.Equal(t, 1, f.db.Client.HcmPerArrival.Query().CountX(f.ctx))
}
