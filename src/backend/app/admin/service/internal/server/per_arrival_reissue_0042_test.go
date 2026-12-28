// 核实资料确有误后按原单重填，已报到的单据仍须等出勤核实回执。
package server_test

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
)

// TestPER0042ArrivalIssueReissue 受阻独立终止后应能按原内容重填，新单必须重新核验审批。
func TestPER0042ArrivalIssueReissue(t *testing.T) {
	x, a := approved0043(t)
	old := x.endIssue42(t, a)
	got := a.officer.call(t, reissuePath43, reissueRequest43(old), 200)
	x.verifyReissue43(t, old, got)
}

// TestPER0042ArrivalReportReissue 有实到时另核当日出勤回执，核实异议不能替代交接。
func TestPER0042ArrivalReportReissue(t *testing.T) {
	x, a := approved0043(t)
	report := a.report42(t, a.before.BusinessDate.Format(time.DateOnly), "门店首次报到")
	a.inspect42(t, report["arrivalId"].(string), 200)
	old := x.endIssue42(t, a)
	a.officer.call(t, reissuePath43, reissueRequest43(old), 409)
	// 无雇佣时只用实际报到生成的人工出勤跟进，模拟原事项已核清。
	id := a.arrivalRow42(t, report).ID
	item := x.db.Client.HcmPerFollowup.Query().Where(hcmperfollowup.ArrivalID(id)).OnlyX(x.ctx)
	item.Update().SetStatus("CLOSED").SetClosedAt(time.Now()).AddVersion(1).ExecX(x.ctx)
	got := a.officer.call(t, reissuePath43, reissueRequest43(old), 200)
	x.verifyReissue43(t, old, got)
}

// endIssue42 登记并核实本人异议，原经办失效后由独立处置人终止。
func (x *formal0037) endIssue42(t *testing.T, a *registeredExecution) *ent.HcmPerDocket {
	t.Helper()
	issue := a.arrival42(t, "objection", a.objectionBody42(t, "OBJECTION", "本人反映资料不符"), 200)
	a.verify42(t, verify42Case{issue["arrivalId"].(string), "VERIFY", "资料确有误，终止后重新填写", 200})
	a.officer = a.approvalAgent(t, "execute", "entry", "verify")
	q := endRequest(a.blockArrivalMessage43(t))
	q["reason"] = "原经办绑定结束，资料需改后重审"
	x.closed0043(t, a, q)
	return x.db.Client.HcmPerDocket.GetX(x.ctx, a.docket.ID)
}
