// 原执行终止和办理单取消的语义不同，验证一人确认及原请求重试。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// access43 用原企业的独立在册账号模拟原单保留的只读入口。
func (a *registeredExecution) access43(t *testing.T) *ent.HcmPerEntryAccess {
	t.Helper()
	u := configActor11(t, a.checker).User
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	binding := db.HcmPersonBinding.Query().Where(b.UserID(int64(u.UserID))).OnlyIDX(ctx)
	return db.HcmPerEntryAccess.Create().SetTenantID(a.before.TenantID).SetBookID(a.before.BookID).SetUserID(int64(u.UserID)).
		SetMemberID(int64(u.MembershipID)).SetBindingID(binding).SetCaseID(a.before.CaseID).SetEpoch(u.Epoch).
		SetRegistrationID(13).SetState("READ_ONLY").SaveX(ctx)
}

// TestPER0043CancelledAccess 原请求重放不增加任务或重置本人可见期。
func TestPER0043CancelledAccess(t *testing.T) {
	a, q := waiting43(t, "PENDING")
	access := a.access43(t)
	require.Equal(t, "TERMINATED", approvalConfirm(t, a.officer, q)["execution"])
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, "CANCELLED", db.HcmPerDocket.GetX(ctx, a.docket.ID).Stage)
	decision := db.HcmPerDecision.Query().OnlyX(ctx)
	require.Nil(t, decision.CheckMemberID)
	require.NotNil(t, decision.DecidedAt)
	// 同一请求返回原决定，不能延长本人查看期限。
	a.officer.call(t, approvalPath+"change", q, 200)
	row := db.HcmPerEntryAccess.GetX(ctx, access.ID)
	require.Equal(t, "CANCELLED", row.State)
	require.Equal(t, access.Version+1, row.Version)
	require.NotNil(t, row.ExpiresAt)
	require.True(t, decision.DecidedAt.Add(30*24*time.Hour).Equal(*row.ExpiresAt))
	job := db.HcmPerDelivery.Query().Where(d.Kind("ENTRY_EXPIRY")).OnlyX(ctx)
	require.Equal(t, decision.CommandID, job.CommandID)
	require.True(t, job.NextAt.Equal(*row.ExpiresAt))
}
