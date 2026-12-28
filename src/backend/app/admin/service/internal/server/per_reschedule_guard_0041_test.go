// 改期与到岗事实交叉核验，沿用真实审批和到岗入口。
package server_test

import (
	"github.com/stretchr/testify/require"
	fact "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"testing"
	"time"
)

// TestPER0041LostInspectorHTTP 在审期间亲验人失权，旧同意和新预览均不得切代。
func TestPER0041LostInspectorHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	perDirect(t, f.fixture, float64(f.x.maker.User.UserID), "arrival")
	f.signVisit(t, f.reader, f.report42(t, f.x.firstDay, "门店报到"))
	child := f.reader.call(t, datePath41+"submit", f.input(0, "lost-visit"), 200)
	item := dateDeskItem41(t, f.x, child)
	q := pendingAction(t, f.checker, approvalAction(item, "APPROVE"))
	f.closeBinding16(t)
	f.checker.call(t, approvalPath+"change", q, 409)
	require.Equal(t, "DATE_APPROVING", f.db.Client.HcmPerDocket.GetX(f.x.ctx, f.docket.ID).Stage)
	f.checker.call(t, approvalPath+"preview", approvalAction(item, "APPROVE"), 409)
	q = approvalAction(item, "RETURN")
	q["reason"] = "原查验人已失权"
	approvalConfirm(t, f.checker, q)
}

// TestPER0041ReplaceInspectorHTTP 送审前只有原签署失效才允许另一人重新签署。
func TestPER0041ReplaceInspectorHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	perDirect(t, f.fixture, float64(f.x.maker.User.UserID), "arrival")
	other := f.approvalAgent(t, "execute", "arrival")
	report := f.report42(t, f.x.firstDay, "门店报到")
	f.signVisit(t, f.reader, report)
	q := arrivalInspectBody42(t, f.registeredExecution, report["arrivalId"].(string))
	other.call(t, arrivalPath42+"inspect", q, 409)
	f.closeBinding16(t)
	f.signVisit(t, other, report)
	require.Equal(t, "INVALID", f.db.Client.HcmPerArrivalCheck.Query().OnlyX(f.x.ctx).State)
	other.call(t, datePath41+"submit", f.input(0, "replace-inspector"), 200)
}

// TestPER0041NewInspectorHTTP 单独更换失效的亲验人后，按新签名自动入职。
func TestPER0041NewInspectorHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	perDirect(t, f.fixture, float64(f.x.maker.User.UserID), "arrival")
	other := f.approvalAgent(t, "execute", "arrival")
	report := f.report42(t, f.x.firstDay, "门店报到")
	f.signVisit(t, other, report)
	db, ctx := f.db.Client, f.x.ctx
	signed := db.HcmPerArrival.Query().Where(fact.Kind("INSPECT")).OnlyX(ctx)
	db.HcmPersonBinding.UpdateOneID(signed.BindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	f.signVisit(t, f.reader, report)
	child := f.reader.call(t, datePath41+"submit", f.input(0, "new-inspector"), 200)
	f.approve(t, child)
	f.checkEntry(t, child)
}
