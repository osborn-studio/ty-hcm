// 查验对不上与本人异议须登记说明、通知经办并阻断到岗确认，核清前不得办理。
package server_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0042ArrivalInspectMismatch 查验对不上真实 HTTP 登记受控说明、通知经办并阻断未核清的到岗确认。
func TestPER0042ArrivalInspectMismatch(t *testing.T) {
	a := arrivalIssueSetup42(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	report := a.officerArrival42(t, "report", a.reportBody42(day, "91"))
	inspected := a.officerArrival42(t, "inspect", arrivalInspectBody42(t, a, report["arrivalId"].(string)))
	// 查验对不上须写明原因，并以独立事实保存，不改写原亲验。
	body := arrivalInspectMismatch42(t, a, report["arrivalId"].(string), "证件号码与原件不一致")
	issue := a.officerArrival42(t, "inspect", body)
	require.Equal(t, "MISMATCH", issue["kind"])
	require.Empty(t, issue["actualDay"])
	require.NotEqual(t, inspected["arrivalId"], issue["arrivalId"])
	a.checkArrivalIssue42(t, "MISMATCH", "证件号码与原件不一致")
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
	// 经办核实异议失效后，按原亲验继续办理。
	a.verifyAs42(t, a.officer, verify42Case{issue["arrivalId"].(string), "INVALID", "核实资料与原件一致", 200})
	require.Equal(t, "APPLIED", approvalConfirm(t, a.officer, entryAction(a.ready, "DISPATCH"))["execution"])
}

// TestPER0042ArrivalSelfObjection 本人异议独立登记、通知经办并在核清后才能确认到岗。
func TestPER0042ArrivalSelfObjection(t *testing.T) {
	a := arrivalIssueSetup42(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	report := a.officerArrival42(t, "report", a.reportBody42(day, "92"))
	a.officerArrival42(t, "inspect", arrivalInspectBody42(t, a, report["arrivalId"].(string)))
	issue := a.officerArrival42(t, "objection", a.objectionBody42(t, "OBJECTION", "本人对联系电话有异议"))
	require.Equal(t, "OBJECTION", issue["kind"])
	require.Empty(t, issue["actualDay"])
	a.checkArrivalIssue42(t, "OBJECTION", "本人对联系电话有异议")
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
	a.verifyAs42(t, a.officer, verify42Case{issue["arrivalId"].(string), "INVALID", "已向本人核实并消除异议", 200})
	require.Equal(t, "APPLIED", approvalConfirm(t, a.officer, entryAction(a.ready, "DISPATCH"))["execution"])
}

// TestPER0042ArrivalIssueGuards 对不上和本人异议都必须写明原因，且不能以核清结果再次覆盖。
func TestPER0042ArrivalIssueGuards(t *testing.T) {
	a := arrivalIssueSetup42(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	report := a.officerArrival42(t, "report", a.reportBody42(day, "93"))
	bad := arrivalInspectMismatch42(t, a, report["arrivalId"].(string), "")
	code, out := postAs42(t, a.officer, "inspect", bad)
	require.Equal(t, 400, code, out)
	code, out = postAs42(t, a.officer, "objection", a.objectionBody42(t, "OTHER", "非法类别"))
	require.Equal(t, 400, code, out)
	code, out = postAs42(t, a.officer, "objection", a.objectionBody42(t, "OBJECTION", ""))
	require.Equal(t, 400, code, out)
	issue := a.officerArrival42(t, "objection", a.objectionBody42(t, "OBJECTION", "本人有异议"))
	a.verifyAs42(t, a.officer, verify42Case{issue["arrivalId"].(string), "INVALID", "核实无误", 200})
	a.verifyAs42(t, a.officer, verify42Case{issue["arrivalId"].(string), "INVALID", "重复核实", 409})
}

// TestPER0042ArrivalInspectNotSeen 未亲眼见到本人或原件同样按对不上登记，没有写明哪里不对仍是参数错误。
func TestPER0042ArrivalInspectNotSeen(t *testing.T) {
	a := arrivalIssueSetup42(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	report := a.officerArrival42(t, "report", a.reportBody42(day, "95"))
	id := report["arrivalId"].(string)
	// 没有原因的未见不得登记，也不落事实。
	code, out := postAs42(t, a.officer, "inspect", arrivalInspectSeen42(t, a, id, arrivalSeen42{Original: true}))
	require.Equal(t, 400, code, out)
	issue := a.officerArrival42(t, "inspect", arrivalInspectSeen42(t, a, id, arrivalSeen42{Original: true, Reason: "本人未到店，只见到证件"}))
	require.Equal(t, "MISMATCH", issue["kind"])
	require.Empty(t, issue["actualDay"])
	a.checkArrivalIssue42(t, "MISMATCH", "本人未到店，只见到证件")
	a.officer.call(t, approvalPath+"preview", entryAction(a.ready, "DISPATCH"), 409)
}

// arrivalIssueSetup42 准备可查验的到岗单并装配企业密封读取设施，便于回读说明原文。
func arrivalIssueSetup42(t *testing.T) *registeredExecution {
	t.Helper()
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	perDirect(t, a.fixture, a.account, "execute")
	reasonReadVault42(t, a.officer)
	return a
}

// arrivalInspectMismatch42 构造查验对不上的现场亲验请求体。
func arrivalInspectMismatch42(t *testing.T, a *registeredExecution, id, reason string) object {
	t.Helper()
	return object{"caseId": fmt.Sprint(a.docket.CaseID), "arrivalId": id, "expectedVersion": fmt.Sprint(a.currentVersion42(t)),
		"personSeen": true, "originalSeen": true, "match": false, "reason": reason, "requestId": rand.Text()}
}

// arrivalInspectSeen42 按观察结果构造现场亲验请求体，未见本人或原件时 match 随之为否。
func arrivalInspectSeen42(t *testing.T, a *registeredExecution, id string, seen arrivalSeen42) object {
	t.Helper()
	return object{"caseId": fmt.Sprint(a.docket.CaseID), "arrivalId": id, "expectedVersion": fmt.Sprint(a.currentVersion42(t)),
		"personSeen": seen.Person, "originalSeen": seen.Original, "match": seen.Person && seen.Original, "reason": seen.Reason, "requestId": rand.Text()}
}

// arrivalSeen42 现场对本人与证件原件的观察结果及说明。
type arrivalSeen42 struct {
	Person   bool   // 是否见到本人
	Original bool   // 是否对照证件原件
	Reason   string // 哪里不对
}

// objectionBody42 构造本人异议请求体。
func (a *registeredExecution) objectionBody42(t *testing.T, kind, reason string) object {
	t.Helper()
	return object{"caseId": fmt.Sprint(a.docket.CaseID), "expectedVersion": fmt.Sprint(a.currentVersion42(t)),
		"kind": kind, "reason": reason, "requestId": rand.Text()}
}

// checkArrivalIssue42 核对异议事实、密封说明、单据仍待到岗与给经办的系统内提醒。
func (a *registeredExecution) checkArrivalIssue42(t *testing.T, kind, reason string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind(kind)).OnlyX(ctx)
	require.Nil(t, row.ActualDay)
	require.NotNil(t, row.ReasonRef)
	require.Equal(t, "ARRIVAL", db.HcmPerDocket.GetX(ctx, a.docket.ID).Stage)
	a.checkIssueFact42(t, kind, reason)
	a.checkIssueNotice42(t, row.CommandID)
}

// checkIssueFact42 回读事实须保留类别、空实际日与解封后的说明原文。
func (a *registeredExecution) checkIssueFact42(t *testing.T, kind, reason string) {
	t.Helper()
	detail := a.officer.call(t, arrivalPath42+"detail", object{"caseId": fmt.Sprint(a.docket.CaseID)}, 200)
	found := false
	for _, raw := range detail["facts"].([]any) {
		fact := raw.(map[string]any)
		if fact["kind"] == kind {
			found = true
			require.Empty(t, fact["actualDay"])
			require.Equal(t, reason, fact["reason"])
		}
	}
	require.True(t, found)
}

// checkIssueNotice42 通知只写系统内事件，不建对外投递。
func (a *registeredExecution) checkIssueNotice42(t *testing.T, commandID int64) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	notice := db.HcmEvent.Query().Where(hcmevent.EventCode("PER_ARRIVAL_NOTICE"), hcmevent.CommandID(commandID)).OnlyX(ctx)
	require.Equal(t, "COMPLETED", notice.Outcome)
	require.Contains(t, notice.ObjectKey, "arrivalNotice:")
	require.Zero(t, db.HcmPerDelivery.Query().Where(hcmperdelivery.Kind("NOTIFY")).CountX(ctx))
}

// readVault42 测试内同时提供说明密封和读取信封，不改变审批原件替身。
type readVault42 struct {
	envelope *per.Envelope // 当前测试随机合成的企业信封
}

// Reader 按受控企业本地测试信封返回读取能力。
func (v readVault42) Reader(int64, string, int32) *per.Envelope {
	return v.envelope
}

// Writer 返回同一信封用于本次随机密钥版本。
func (v readVault42) Writer(context.Context, *ent.Tx, int64, string) (*per.Envelope, error) {
	return v.envelope, nil
}

// reasonReadVault42 在指定已登录测试身份上注入可读可写的企业信封。
func reasonReadVault42(t *testing.T, f *fixture) {
	t.Helper()
	k := per.EnvelopeKeys{Tenant: 1, Version: 1}
	rand.Read(k.SealKey[:])
	rand.Read(k.MatchKey[:])
	k.SealCheck, k.MatchCheck = k.Checks()
	v, err := per.NewEnvelope(k)
	ensure(t, err)
	next := f.http
	f.http = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(perstore.WithEnterpriseVault(r.Context(), readVault42{v})))
	})
}

// TestPER0042ArrivalNotices 仅本单现经办可读提示，响应只含原单和站内事件时点。
func TestPER0042ArrivalNotices(t *testing.T) {
	x, a := approved0043(t)
	id := fmt.Sprint(a.docket.CaseID)
	in := object{"caseId": id}
	a.arrival42(t, "objection", a.objectionBody42(t, "OBJECTION", "本人反映证件号码不符"), 200)
	// 按事件原始时点比对完整响应，不能附带说明、身份或材料。
	notice := x.db.Client.HcmEvent.Query().Where(hcmevent.EventCode("PER_ARRIVAL_NOTICE")).OnlyX(x.ctx)
	out := a.arrival42(t, "notices", in, 200)
	require.Equal(t, object{"caseId": id, "changedAt": []any{notice.CreatedAt.UTC().Format(time.RFC3339Nano)}}, out)
	// 有经办资格的另一人也不能代读本单提示。
	other := a.approvalAgent(t, "entry")
	code, reply := postAs42(t, other, "notices", in)
	require.Equal(t, 403, code, reply)
	a.arrival42(t, "notices", object{"caseId": "0"}, 400)
}
