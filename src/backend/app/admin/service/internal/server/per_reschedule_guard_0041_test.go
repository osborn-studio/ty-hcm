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

// TestPER0041PendingObjectionHTTP 异议使旧同意失效，撤回后才准核实和重验。
func TestPER0041PendingObjectionHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	perDirect(t, f.fixture, float64(f.x.maker.User.UserID), "arrival")
	reasonVault0016(t, f.reader)
	report := f.report42(t, f.x.firstDay, "门店报到")
	f.signVisit(t, f.reader, report)
	child := f.reader.call(t, datePath41+"submit", f.input(0, "pending-issue"), 200)
	item := dateDeskItem41(t, f.x, child)
	q := pendingAction(t, f.checker, approvalAction(item, "APPROVE"))
	issue := f.arrival42(t, "objection", f.objectionBody42(t, "OBJECTION", "本人反映资料有误"), 200)
	// 在审期间不得直接核实跳过退回或撤回。
	id := issue["arrivalId"].(string)
	f.verify42(t, verify42Case{id, "INVALID", "核验资料正确", 409})
	f.checker.call(t, approvalPath+"change", q, 409)
	approvalConfirm(t, f.reader, approvalAction(item, "WITHDRAW"))
	f.verify42(t, verify42Case{id, "INVALID", "核验资料正确", 200})
	f.signVisit(t, f.reader, report)
	f.reader.call(t, datePath41+"submit", f.input(0, "resolved-issue"), 200)
}

// TestPER0041AppliedAbsenceHTTP 已落实计划可记异议，核实失效才准确认确未到。
func TestPER0041AppliedAbsenceHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	reasonVault0016(t, f.reader)
	child := f.reader.call(t, datePath41+"submit", f.input(0, "absent-plan"), 200)
	q := cancel0017(f.ready, "NO_SHOW")
	q["reason"] = "已与本人和店长核实确未到岗"
	f.reader.call(t, approvalPath+"preview", q, 409)
	f.approve(t, child)
	f.reader.call(t, approvalPath+"preview", q, 200)
	issue := f.arrival42(t, "objection", f.objectionBody42(t, "MISMATCH", "现场发现资料对不上"), 200)
	f.reader.call(t, approvalPath+"preview", q, 409)
	f.verify42(t, verify42Case{issue["arrivalId"].(string), "INVALID", "原记录核实无误", 200})
	f.reader.call(t, approvalPath+"preview", q, 200)
}

// TestPER0041WithdrawnAbsenceHTTP 已撤回且确未到可正常关闭，保留原单关闭核查。
func TestPER0041WithdrawnAbsenceHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	reasonVault0016(t, f.reader)
	child := f.reader.call(t, datePath41+"submit", f.input(0, "withdraw-before-absence"), 200)
	approvalConfirm(t, f.reader, approvalAction(dateDeskItem41(t, f.x, child), "WITHDRAW"))
	q := cancel0017(f.ready, "NO_SHOW")
	q["reason"] = "已与本人和店长核实确未到岗"
	require.Equal(t, "TERMINATED", approvalConfirm(t, f.reader, q)["execution"])
}

// TestPER0041LateMessageHTTP 亲验后另日到店消息须先核实，核清后只办一次改期及入职。
func TestPER0041LateMessageHTTP(t *testing.T) {
	f := beginDate41(t, 1)
	perDirect(t, f.fixture, float64(f.x.maker.User.UserID), "arrival")
	reasonVault0016(t, f.reader)
	f.signVisit(t, f.reader, f.report42(t, f.x.firstDay, "门店报到"))
	msg := f.arrival42(t, "message", f.messageBody42(f.today.AddDate(0, 0, -1).Format(time.DateOnly), "另一天报到"), 200)
	in := f.input(0, "late-message")
	f.reader.call(t, datePath41+"submit", in, 409)
	require.Equal(t, "READY", originalExecution41(t, f.x, f.docket).State)
	// 核实后，同日补充消息不再另外阻断已完成的亲验。
	f.verify42(t, verify42Case{msg["arrivalId"].(string), "INVALID", "门店核实另一天错误", 200})
	f.arrival42(t, "message", f.messageBody42(f.x.firstDay, "当天补充记录"), 200)
	child := f.reader.call(t, datePath41+"submit", in, 200)
	f.approve(t, child)
	f.checkEntry(t, child)
}
