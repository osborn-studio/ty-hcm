// 到岗动作、消息定位及本人操作回执按不同的授权读取。
package server_test

import (
	"crypto/rand"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
	"time"
)

// TestPERPage0005Names 同名未核不影响其余资料核验。
func TestPERPage0005Names(t *testing.T) {
	q := per.DeskCase{Tenant: 1, Business: "PER", Kind: "ENTRY", Stage: "VERIFY", NameReview: true, Subject: "applicant"}
	p, ok := q.Progress(per.DeskAccess{Tenant: 1, Root: "handler", Current: true, Allowed: []string{"VERIFY", "RETURN_FIELDS", "SUBMIT"}})
	require.True(t, ok)
	require.ElementsMatch(t, []string{"VERIFY", "RETURN_FIELDS"}, p.Actions)
}

// TestPERPage0005Arrival 原事实与核实逐条对应，核实不能关闭其他消息。
func TestPERPage0005Arrival(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.enableArrival42(t)
	reasonVault0016(t, a.reader)
	day := a.before.BusinessDate.Format(time.DateOnly)
	q := a.messageBody42(day, "合成门店")
	first := a.arrival42(t, "message", q, 200)
	a.arrival42(t, "message", a.messageBody42(day, "另一条消息"), 200)
	a.verifyAs42(t, a.reader, verify42Case{first["arrivalId"].(string), "INVALID", "核实本人未到", 200})
	checkArrivalDetails(t, a, q, first)
}

// checkArrivalDetails 只返回本经办自己的请求号。
func checkArrivalDetails(t *testing.T, a *registeredExecution, q, first object) {
	t.Helper()
	out := a.detail42(t, 200)
	require.NotEmpty(t, out["businessDay"])
	require.NotEmpty(t, out["zone"])
	require.Contains(t, out["actions"], "VERIFY_DATE")
	list := a.reader.call(t, "enterprise-personnel/entries/list", object{}, 200)
	require.Contains(t, list["items"].([]any)[0].(object)["actions"], "VERIFY_DATE")
	// 只有本人有权回查本次请求号。
	facts := out["facts"].([]any)
	require.NotEmpty(t, facts[0].(object)["actorName"])
	require.Equal(t, q["requestId"], facts[0].(object)["requestId"])
	require.Equal(t, false, facts[0].(object)["pending"])
	require.Equal(t, true, facts[1].(object)["pending"])
	require.Equal(t, first["arrivalId"], facts[2].(object)["priorId"])
}

// TestPERPage0005Absence 已取消后只允许确认人读取自己的操作回执。
func TestPERPage0005Absence(t *testing.T) {
	a, q := waiting43(t, "PENDING")
	approvalConfirm(t, a.officer, q)
	in := object{"caseId": fmt.Sprint(a.docket.CaseID), "resultOnly": true, "requestId": q["requestId"]}
	out := a.officerArrival42(t, "detail", in)
	require.Equal(t, "TERMINATED", out["executionState"])
	require.NotEmpty(t, out["confirmedBy"])
	require.Contains(t, out, "releasedSeats")
	require.Equal(t, []any{}, out["facts"])
	code, denied := postAs42(t, a.reader, "detail", in)
	require.Equal(t, 403, code)
	require.NotContains(t, denied, "confirmedBy")
}

// TestPERPage0005Early 计划日前也能查验本人并按实际日提改期。
func TestPERPage0005Early(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF", future: true})
	e2eFillSelf(t, &e)
	e2eVerifyOriginals(t, &e)
	e2eNameReview(t, &e)
	e2eSubmitAndApprove(t, &e)
	actions := pageList1(t, e.x.reader, "entries", object{})["actions"]
	require.NotContains(t, actions, "ACTUAL_DATE")
	// 只有执行权可查验，按实发起改期须另获到岗改期权。
	perDirect(t, e.x.fixture, float64(e.x.maker.User.UserID), "arrival")
	actions = pageList1(t, e.x.reader, "entries", object{})["actions"]
	require.Contains(t, actions, "ACTUAL_DATE")
	require.Contains(t, actions, "MISMATCH")
	require.NotContains(t, actions, "ARRIVED")
	checkDateReceipt(t, e)
}

// checkDateReceipt 本人首次提交后可不依赖本机缓存找回命令。
func checkDateReceipt(t *testing.T, e e2eCase) {
	t.Helper()
	q := object{"caseId": e.caseID, "revisionId": e.revision, "day": e.x.firstDay, "requestId": rand.Text()}
	p := e.x.reader.call(t, datePath41+"preview", q, 200)
	require.Contains(t, p, "noProbation")
	q["reason"] = "双方确认提前到岗"
	child := e.x.reader.call(t, datePath41+"submit", q, 200)
	read := e.x.reader.call(t, datePath41+"read", object{"caseId": e.caseID}, 200)
	require.Equal(t, child["caseId"], read["caseId"])
	require.Equal(t, q["requestId"], read["requestId"])
	require.Equal(t, "READY", read["entryState"])
	require.Equal(t, "入职改期", e2eDesk(t, e.x.checker, "pending", child["caseId"].(string))["title"])
}

// TestPERPage0005Expiry 改期仅给有效期对应的本人证件原件。
func TestPERPage0005Expiry(t *testing.T) {
	_, v, d := rescheduleApproved41(t)
	q := object{"caseId": fmt.Sprint(d.CaseID), "revisionId": fmt.Sprint(d.RevisionID), "day": d.EffectiveOn.AddDate(0, 0, 1).Format(time.DateOnly), "requestId": rand.Text()}
	p := v.reader.call(t, datePath41+"preview", q, 200)
	require.Equal(t, "CHECK_EXPIRY", p["action"])
	require.Len(t, p["originals"], 1)
	r := p["originals"].([]any)[0].(object)
	require.NotEmpty(t, r["assetId"])
	require.NotEqual(t, "BANK_CARD", r["category"])
	require.NotContains(t, r, "content")
}

// TestPERPage0005ArrivalLock 查验当次返回受阻结论，重放仍按当次查验。
func TestPERPage0005ArrivalLock(t *testing.T) {
	f := beginDate41(t, 1)
	perDirect(t, f.fixture, float64(f.x.maker.User.UserID), "arrival")
	arrivalLock44(t, f.x, f.registeredExecution, f.x.firstDay)
	report := f.report42(t, f.x.firstDay, "门店报到")
	q := object{"caseId": fmt.Sprint(f.docket.CaseID), "arrivalId": report["arrivalId"], "expectedVersion": fmt.Sprint(f.currentVersion42(t)), "personSeen": true, "originalSeen": true, "match": true, "requestId": rand.Text()}
	got := f.reader.call(t, arrivalPath42+"inspect", q, 200)
	require.Equal(t, "PER_PERIOD_LOCK", got["issue"])
	require.Equal(t, got, f.reader.call(t, arrivalPath42+"inspect", q, 200))
}
