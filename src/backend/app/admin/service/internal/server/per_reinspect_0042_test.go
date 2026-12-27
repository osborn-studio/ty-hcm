// 退回后保留实到，只在旧尝试已作废时另记亲验。
package server_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0042Reinspect 验证在办及作废的改期尝试对同一报到重验的影响。
func TestPER0042Reinspect(t *testing.T) {
	a := execution0017(t)
	w := a.arrivalWrite42(t)
	loc, err := time.LoadLocation(w.Zone)
	require.NoError(t, err)
	w.Actual = w.At.In(loc).AddDate(0, 0, -1).Format(time.DateOnly)
	report := a.append42(t, w)
	w.Expected++
	w.Source++
	w.Inspection = &data.ArrivalVisit{ID: report.ID, Edition: report.FactNo, Episode: report.EpisodeKey, At: w.At}
	old := a.append42(t, w)
	// 提交在审期间不得重签，退回后由原报到另起亲验。
	w.Expected++
	w.Source++
	a.attempt42(t, old, "SUBMITTED", 1)
	a.rejectVisit42(t, w)
	a.attempt42(t, old, "INVALID", 2)
	a.recheck42(t, w, old)
}

// attempt42 追加同一尝试的受理或作废版本，不覆盖原亲验。
func (a *registeredExecution) attempt42(t *testing.T, old *ent.HcmPerArrival, state string, edition int64) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	e := db.HcmExecution.Query().OnlyX(ctx)
	db.HcmPerArrivalCheck.Create().SetTenantID(old.TenantID).SetBookID(old.BookID).SetCaseID(old.CaseID).SetRevisionID(old.RevisionID).
		SetArrivalID(*old.PriorID).SetInspectionID(old.ID).SetEntryExecID(e.ID).SetTryKey("first-visit").
		SetEdition(edition).SetState(state).SetBlocks([]byte("[]")).SetCommandID(old.CommandID).ExecX(ctx)
}

// rejectVisit42 以新命令验证在审及重复签署不产生事实。
func (a *registeredExecution) rejectVisit42(t *testing.T, w data.ArrivalWrite) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	w.Command = tx.HcmPerArrival.GetX(ctx, w.Inspection.ID).CommandID
	// 确保拒绝原因来自尝试状态或归属，而非两次亲验时间相同。
	v := *w.Inspection
	w.At = w.At.Add(time.Minute)
	v.At, w.Inspection = w.At, &v
	_, err = data.AppendArrival(ctx, tx, w)
	require.ErrorIs(t, err, roles.ErrConflict)
}

// recheck42 亲验版递增，旧报到日、永久键及原件版本均不变。
func (a *registeredExecution) recheck42(t *testing.T, w data.ArrivalWrite, old *ent.HcmPerArrival) {
	t.Helper()
	w.At = w.At.AddDate(0, 0, 1)
	w.Inspection.At = w.At
	next := a.append42(t, w)
	require.Equal(t, old.FactNo+1, next.FactNo)
	require.Equal(t, old.EpisodeKey, next.EpisodeKey)
	require.Equal(t, old.PriorID, next.PriorID)
	require.Equal(t, old.ActualDay, next.ActualDay)
	require.NotEqual(t, old.ID, next.ID)
	a.replay42(t, w, next)
	// 新签署后不能把已作废的旧尝试当成再次重签的依据。
	w.Expected++
	a.rejectVisit42(t, w)
	ctx := viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, 3, a.db.Client.HcmPerArrival.Query().CountX(ctx))
}

// replay42 重签也按原命令回读，不能用亲验顺序推算报到版本。
func (a *registeredExecution) replay42(t *testing.T, w data.ArrivalWrite, next *ent.HcmPerArrival) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	w.Command = next.CommandID
	w.CheckView = func(_ context.Context, _ *ent.Tx, d *ent.HcmPerDocket) error {
		require.Equal(t, w.Case, d.CaseID)
		return nil
	}
	// 当前版的重放得到同一行，误传报到版则拒绝。
	got, err := data.AppendArrival(ctx, tx, w)
	require.NoError(t, err)
	require.Equal(t, next.ID, got.ID)
	bad := *w.Inspection
	bad.Edition++
	w.Inspection = &bad
	_, err = data.AppendArrival(ctx, tx, w)
	require.ErrorIs(t, err, roles.ErrConflict)
}
