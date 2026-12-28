// 预览只核对页面，不补做停权；截止后缺少真实停权回执时任何状态都不得改变。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPERExitCutPreviewNoWrite 截止后未停权的确认预览必须冲突，且不写停权、来源、回执或会话代次。
func TestPERExitCutPreviewNoWrite(t *testing.T) {
	a := newExitCut52(t)
	a.issue52(t)
	cut, task := a.exitTask(t, a.job.ID)
	a.grant52(t, a.account, "confirm_exit")
	q := entryAction(a.ready, "CONFIRM_EXIT")
	a.choose0037(t, cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly))
	beforeChanges := a.db.Client.HcmPerChange.Query().CountX(a.ctx)
	a.checker.call(t, approvalPath+"preview", q, 409)
	assertPreviewUnchanged(t, a, cut, task)
	require.Equal(t, beforeChanges, a.db.Client.HcmPerChange.Query().CountX(a.ctx))
}

// assertPreviewUnchanged 确认预览未补停权、未撤源、未改回执和账号代次。
func assertPreviewUnchanged(t *testing.T, a *exitCut52, cut *ent.HcmPerExitCurrent, task *ent.HcmPerDelivery) {
	t.Helper()
	require.Nil(t, a.db.Client.HcmPerExitCurrent.GetX(a.ctx, cut.ID).CutAt)
	now := a.db.Client.HcmPerDelivery.GetX(a.ctx, task.ID)
	require.Equal(t, "PENDING", now.State)
	require.Zero(t, now.Attempt)
	require.Nil(t, now.ReceiptKey)
	require.Nil(t, now.ReceiptRef)
	a.notRevoked(t)
}
