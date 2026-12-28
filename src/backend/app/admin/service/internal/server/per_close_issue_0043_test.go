// 已核实批准内容错误与普通依赖等待的独立关单边界。
package server_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
)

// TestPER0043ApprovedErrorHTTP 经办仍在职，仅凭本次已核实异议走独立终止并保留报到交接。
func TestPER0043ApprovedErrorHTTP(t *testing.T) {
	x, a := approved0043(t)
	report := a.arrivalRow42(t, a.report42(t, a.before.BusinessDate.Format(time.DateOnly), "正式报到"))
	issue := a.arrival42(t, "objection", a.objectionBody42(t, "OBJECTION", "证件号码不符"), 200)
	verified := a.verify42(t, verify42Case{issue["arrivalId"].(string), "VERIFY", "核实证件号码错误须改批准内容", 200})
	q := a.issueBlock43(t, "PER_BASIS_INVALID")
	// 有处置权的受阻登记人禁止自行终止。
	a.officer.call(t, approvalPath+"preview", q, 409)
	x.closed0043(t, a, q)
	proof := x.stopProof0043(t, a)
	require.Equal(t, "REPORT", proof["state"])
	require.EqualValues(t, report.ID, proof["report"])
	require.EqualValues(t, x.attendance0043(t, a, report), proof["handoff"])
	require.EqualValues(t, a.arrivalRow42(t, verified).ID, proof["correction"])
}

// TestPER0043DependencyStopHTTP 核实异议不成立后仍在正常等候到岗，不能以依赖暂缺关单。
func TestPER0043DependencyStopHTTP(t *testing.T) {
	x, a := approved0043(t)
	issue := a.arrival42(t, "objection", a.objectionBody42(t, "MISMATCH", "证件待核实"), 200)
	a.verify42(t, verify42Case{issue["arrivalId"].(string), "INVALID", "原批准内容无误", 200})
	q := a.issueBlock43(t, "PER_DEPENDENCY")
	a.checker.call(t, approvalPath+"preview", q, 409)
	require.Zero(t, x.db.Client.HcmPerDecision.Query().Where(hcmperdecision.RevisionID(a.before.ID)).CountX(x.ctx))
}

// issueBlock43 另人登记受阻，原经办不撤权、不结束绑定。
func (a *registeredExecution) issueBlock43(t *testing.T, want string) object {
	t.Helper()
	perDirect(t, a.fixture, a.account, "terminate")
	reasonVault0016(t, a.checker)
	a.officer = a.approvalAgent(t, "execute", "entry", "terminate")
	blocked := approvalConfirm(t, a.officer, entryAction(a.ready, "BLOCK"))
	require.Equal(t, "BLOCKED", blocked["execution"])
	require.Equal(t, want, blocked["issue"])
	q := endRequest(blocked)
	q["reason"] = "已核本单批准资料，申请独立处置"
	return q
}
