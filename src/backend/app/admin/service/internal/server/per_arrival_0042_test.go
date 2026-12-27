// 验证审批、实到仓储和执行使用同一原单的持久化状态与事实。
package server_test

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0042ApprovedVisit 从实际终审结果登记报到及亲验，交回原执行并重放。
func TestPER0042ApprovedVisit(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	w := a.arrivalWrite42(t)
	report := a.append42(t, w)
	require.Equal(t, "REPORT", report.Kind)
	// 亲验以报到记录为依据，不重写计划或审批。
	w.Expected++
	w.Source++
	w.Inspection = &data.ArrivalVisit{ID: report.ID, Episode: report.EpisodeKey, Edition: report.FactNo, At: w.At}
	check := a.append42(t, w)
	require.Equal(t, "INSPECT", check.Kind)
	require.Equal(t, report.ID, *check.PriorID)
	a.applyOnce16(t)
	a.checkConfirmation42(t, report, check)
}

// arrivalWrite42 从登录、当前批准和实际绑定装配仓储输入，不手改审批状态。
func (a *registeredExecution) arrivalWrite42(t *testing.T) data.ArrivalWrite {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	u := configActor11(t, a.officer).User
	actor := roles.Actor{TenantID: u.TenantID, UserID: u.UserID, MembershipID: u.MembershipID, BookID: u.BookID,
		Epoch: u.Epoch, SelectionEnabled: u.SelectionEnabled, Choice: u.Choice}
	d := db.HcmPerDocket.GetX(ctx, a.docket.ID)
	require.Equal(t, "ARRIVAL", d.Stage)
	// 指令、门店与实际查验身份均来自原账套。
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.execute"), hcmdirectgrant.UserID(int64(u.UserID))).OnlyX(ctx)
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(d.RevisionID)).OnlyX(ctx)
	day := *a.before.BusinessDate
	return data.ArrivalWrite{Session: actor, Tenant: d.TenantID, Book: d.BookID, Company: d.CompanyKey, Store: d.OrgID,
		Subject: d.SubjectKey, Case: d.CaseID, Revision: d.RevisionID, Expected: d.Version, Member: g.MembershipID, Binding: g.BindingID,
		Actor: db.HcmPersonBinding.GetX(ctx, g.BindingID).PersonKey, Source: 31, Basis: e.InputDigest,
		Actual: day.Format(time.DateOnly), Zone: "Asia/Shanghai", At: time.Now().UTC()}
}

// append42 在独立事务内受理当前事实和原单版本。
func (a *registeredExecution) append42(t *testing.T, w data.ArrivalWrite) *ent.HcmPerArrival {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := a.db.Client.Tx(ctx)
	require.NoError(t, err)
	defer cleanup.Finish(tx.Rollback)
	// 两次操作各有唯一的受理记录。
	w.Command = tx.HcmCommand.Create().SetTenantID(w.Tenant).SetBookID(w.Book).SetActorKey(w.Actor).SetActionCode("ARRIVE").
		SetObjectKey(w.Subject).SetRequestKey(rand.Text()).SetRequestDigest(w.Basis).SetTraceID(rand.Text()).SetOutcome("ACCEPTED").SetResultRef("accepted").SaveX(ctx).ID
	row, err := data.AppendArrival(ctx, tx, w)
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	return row
}

// checkConfirmation42 确认只能由本次执行命令写入，重试不产生第二次确认。
func (a *registeredExecution) checkConfirmation42(t *testing.T, report, check *ent.HcmPerArrival) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	e := db.HcmExecution.Query().Where(hcmexecution.RevisionID(report.RevisionID)).OnlyX(ctx)
	c := db.HcmPerArrivalCheck.Query().Where(hcmperarrivalcheck.RevisionID(report.RevisionID)).OnlyX(ctx)
	require.Equal(t, "CONFIRMED", c.State)
	require.Equal(t, e.ID, c.EntryExecID)
	require.Equal(t, report.ID, c.ArrivalID)
	require.NotNil(t, c.InspectionID)
	require.Equal(t, check.ID, *c.InspectionID)
	require.Equal(t, "PER_DISPATCH", db.HcmCommand.GetX(ctx, c.CommandID).ActionCode)
}
