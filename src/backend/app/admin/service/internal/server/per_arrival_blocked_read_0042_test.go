// 受阻后核实经办与独立处置人可读到岗、查验结论及锁定依据，普通到岗确认人仍按原规则关闭。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
)

// TestPER0042ArrivalBlockedRead 受阻后按核实或处置权放行回读，普通到岗确认人仍被原规则关闭。
func TestPER0042ArrivalBlockedRead(t *testing.T) {
	x, a := approved0043(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	ordinary := a.approvalAgent(t, "execute")
	report := a.report42(t, day, "94")
	a.inspect42(t, report["arrivalId"].(string), 200)
	arrivalLock44(t, x, a, day)
	blocked := approvalConfirm(t, a.reader, entryAction(a.ready, "BLOCK"))
	require.Equal(t, "BLOCKED", blocked["execution"])
	require.Equal(t, "PER_PERIOD_LOCK", blocked["issue"])
	// 核实经办可读本单报到、查验和锁期依据。
	detail := blockedDetail44(t, a, a.reader, 200)
	a.checkBlockedDetail44(t, detail, day)
	// 独立处置人同样可读。
	perDirect(t, a.fixture, a.account, "terminate")
	detail = blockedDetail44(t, a, a.checker, 200)
	a.checkBlockedDetail44(t, detail, day)
	// 普通到岗确认人仍按关窗规则拒绝。
	code, out := postAs42(t, ordinary, "detail", object{"caseId": fmt.Sprint(a.docket.CaseID)})
	require.Equal(t, 409, code, out)
}

// arrivalLock44 为本次入职日创建双人核准的 ENTRY 锁，供受阻读取锁定依据。
func arrivalLock44(t *testing.T, x *formal0037, a *registeredExecution, day string) *ent.HcmPerPeriodLock {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	start, err := time.Parse(time.DateOnly, day)
	require.NoError(t, err)
	grant := db.HcmDirectGrant.Query().Where(hcmdirectgrant.UserID(int64(x.checkerHR.User.UserID))).FirstX(ctx)
	raw, sum := digestSpec(t, object{"bookId": fmt.Sprint(x.book.ID), "company": "co1", "business": "ENTRY", "from": day})
	when := time.Now().UTC().Add(-time.Second)
	p := db.HcmPerPolicy.Create().SetTenantID(1).SetKind("APPROVAL").SetPolicyKey("entry-lock-" + rand.Text()).
		SetRevisionNo(1).SetApprovalRef("approved-lock").SetValidFrom(start).SetSpec(raw).SetDigest(sum).
		SetState("REQUESTED").SetMakerBindingID(a.docket.OwnerBindingID).SaveX(ctx)
	// 核准和启用在查验前已经完成。
	db.HcmPerPolicy.UpdateOne(p).SetState("CONFIRMED").SetCheckerBindingID(grant.BindingID).SetDecisionAt(when).AddVersion(1).ExecX(ctx)
	return db.HcmPerPeriodLock.Create().SetTenantID(1).SetBookID(x.book.ID).SetCompanyKey("co1").SetBusinessCode("ENTRY").
		SetPolicyID(p.ID).SetActivatedAt(when).SetProofKey("approved-lock").SetValidFrom(start).SetValidUntil(start.AddDate(0, 0, 1)).SaveX(ctx)
}

// blockedDetail44 以指定身份回读原单到岗明细。
func blockedDetail44(t *testing.T, a *registeredExecution, f *fixture, want int) object {
	t.Helper()
	code, out := postAs42(t, f, "detail", object{"caseId": fmt.Sprint(a.docket.CaseID)})
	require.Equal(t, want, code, out)
	return out
}

// checkBlockedDetail44 核对实到、亲验、执行受阻原因与锁期依据均可回读。
func (a *registeredExecution) checkBlockedDetail44(t *testing.T, out object, day string) {
	t.Helper()
	require.Equal(t, "BLOCKED", out["executionState"])
	require.Equal(t, "PER_PERIOD_LOCK", out["issue"])
	require.NotEmpty(t, out["lockBasis"])
	require.Contains(t, fmt.Sprint(out["lockBasis"]), "ENTRY")
	require.Contains(t, fmt.Sprint(out["lockBasis"]), day)
	// 页面按每把锁的起止日期说明，凭据和内部编号不外传。
	start, err := time.Parse(time.DateOnly, day)
	require.NoError(t, err)
	var basis struct{ Locks []map[string]string }
	require.NoError(t, json.Unmarshal([]byte(fmt.Sprint(out["lockBasis"])), &basis))
	require.Equal(t, []map[string]string{{"business": "ENTRY", "from": day, "until": start.AddDate(0, 0, 1).Format(time.DateOnly)}}, basis.Locks)
	require.Equal(t, day, out["actualDay"])
	require.Len(t, out["facts"], 2)
}
