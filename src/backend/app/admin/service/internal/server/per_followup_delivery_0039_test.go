// 未接外部系统时只允许把投递意图转人工核对并登记结果，不发送也不虚构对方回执。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// deliveryResult39 收拢一次人工核对结果请求的业务值。
type deliveryResult39 struct {
	result, key, ref, proof string // 结果、回执键、受控回执和依据
}

// TestPER0039FollowupManual 尚未真实尝试的外部交接不能转人工核对，投递保持待处理。
func TestPER0039FollowupManual(t *testing.T) {
	a, item := workDeliveryFixture39(t, false)
	body := followupManualBody39(a, item)
	a.followupAs(t, a.reader, followupCall38{"manual", body}, 409)
	// 未转人工前也不能用人工终态或待查登记绕行。
	a.followupAs(t, a.reader, followupCall38{"result", a.resultBody39(item, deliveryResult39{"CLOSED", "row-1", "signed-1", "manual-proof"})}, 409)
	a.followupAs(t, a.reader, followupCall38{"result", a.resultBody39(item, deliveryResult39{"UNRESOLVED", "", "", "pending-check"})}, 409)
	a.checkManualPending39(t, item)
}

// TestPER0039FollowupManualAttempted 已有真实尝试后可转人工并登记待查依据。
func TestPER0039FollowupManualAttempted(t *testing.T) {
	a, item := workDeliveryFixture39(t, true)
	body := followupManualBody39(a, item)
	out := a.followupAs(t, a.reader, followupCall38{"manual", body}, 200)
	require.Equal(t, "MANUAL", out["state"])
	require.Equal(t, "1", out["attempt"])
	require.Equal(t, out["state"], a.followupAs(t, a.reader, followupCall38{"manual", body}, 200)["state"])
	unresolved := object{"caseId": fmt.Sprint(a.docket.CaseID), "followupId": item["id"], "expectedVersion": item["version"],
		"result": "UNRESOLVED", "proofRef": "manual-unresolved", "requestId": rand.Text()}
	res := a.followupAs(t, a.reader, followupCall38{"result", unresolved}, 200)
	require.Equal(t, "MANUAL", res["state"])
	require.Equal(t, "MANUAL", res["action"])
	a.checkManualEvidence39(t, item)
}

// checkManualPending39 未尝试项保持待处理，不产生人工核对证据。
func (a *registeredExecution) checkManualPending39(t *testing.T, item object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDelivery.Query().Where(hcmperdelivery.TenantID(1), hcmperdelivery.FollowupID(mustID38(t, fmt.Sprint(item["id"])))).OnlyX(ctx)
	require.Equal(t, "PENDING", d.State)
	require.Equal(t, int32(0), d.Attempt)
	require.Nil(t, d.ReceiptKey)
	require.Nil(t, d.LeaseUntil)
	require.False(t, db.HcmPerEvidence.Query().Where(hcmperevidence.FollowupID(mustID38(t, fmt.Sprint(item["id"]))),
		hcmperevidence.ProofKind("MANUAL_CHECK")).ExistX(ctx))
}

// TestPER0039FollowupManualResult 已真实尝试且人工取回受控回执时按既有确认规则回写本地。
func TestPER0039FollowupManualResult(t *testing.T) {
	a, item := workDeliveryFixture39(t, true)
	manual := a.followupAs(t, a.reader, followupCall38{"manual", followupManualBody39(a, item)}, 200)
	require.Equal(t, "MANUAL", manual["state"])
	// 人工取回真实回执后，既有确认链更新投递、交接与结清状态。
	closed := a.resultBody39(item, deliveryResult39{"CLOSED", "row-2", "signed-2", "manual-proof"})
	got := a.followupAs(t, a.reader, followupCall38{"result", closed}, 200)
	require.Equal(t, "SUCCESS", got["state"])
	require.Equal(t, "CLOSED", got["action"])
	again := a.followupAs(t, a.reader, followupCall38{"result", closed}, 200)
	require.Equal(t, got["state"], again["state"])
	require.Equal(t, "REPLAY", again["action"])
	a.checkManualSuccess39(t, item, got)
}

// checkManualSuccess39 核对既有确认链落库的投递、交接回执、事项结清和命令唯一性。
func (a *registeredExecution) checkManualSuccess39(t *testing.T, item, got object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDelivery.GetX(ctx, mustID38(t, fmt.Sprint(got["deliveryId"])))
	require.Equal(t, "SUCCESS", d.State)
	require.Equal(t, int32(1), d.Attempt)
	require.Equal(t, "row-2", *d.ReceiptKey)
	require.Equal(t, "signed-2", *d.ReceiptRef)
	row := db.HcmPerFollowup.GetX(ctx, mustID38(t, fmt.Sprint(item["id"])))
	require.Equal(t, "CLOSED", row.Status)
	h := db.HcmPerHandoff.Query().Where(hcmperhandoff.TenantID(1), hcmperhandoff.FollowupID(mustID38(t, fmt.Sprint(item["id"])))).OnlyX(ctx)
	require.Equal(t, "CONFIRMED", h.State)
	require.NotNil(t, h.ReceiptRef)
	require.Equal(t, "signed-2", *h.ReceiptRef)
	// 同请求重放不得再生成结果命令和证据。
	cmd := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_DELIVERY_RESULT")).OnlyX(ctx)
	proofs := db.HcmPerEvidence.Query().Where(hcmperevidence.CommandID(cmd.ID), hcmperevidence.FollowupID(row.ID))
	require.Equal(t, 1, proofs.Clone().Where(hcmperevidence.ProofKind("MANUAL_CHECK")).CountX(ctx))
	require.Equal(t, 1, proofs.Where(hcmperevidence.ProofKind("RECEIPT")).CountX(ctx))
}

// workDeliveryFixture39 用正式入职与报到建立真实工作，再登记一条带下游意图的逐日事项。
func workDeliveryFixture39(t *testing.T, attempted bool) (*registeredExecution, object) {
	t.Helper()
	a, day := workSetup39(t)
	row := registerWork39(t, a, day)
	if attempted {
		claimAttempt39(t, a, row)
	}
	return a, workItem39(t, a, row)
}

// workSetup39 走完正式报到、亲验与到岗生效，并授原经办交接动作。
func workSetup39(t *testing.T) (*registeredExecution, string) {
	t.Helper()
	a := followupExecution(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	perDirect(t, a.fixture, a.account, "execute")
	day := a.before.BusinessDate.Format(time.DateOnly)
	report := a.officerArrival42(t, "report", a.reportBody42(day, "31"))
	a.officerArrival42(t, "inspect", object{"caseId": fmt.Sprint(a.docket.CaseID), "arrivalId": fmt.Sprint(report["arrivalId"]),
		"expectedVersion": fmt.Sprint(a.currentVersion42(t)), "personSeen": true, "originalSeen": true, "match": true, "requestId": rand.Text()})
	a.applyOnce16(t)
	perDirect(t, a.fixture, followupUser(t, a), "handle")
	return a, day
}

// workItem39 回读刚登记的工作交接事项。
func workItem39(t *testing.T, a *registeredExecution, row *ent.HcmPerFollowup) object {
	t.Helper()
	detail := a.followupAs(t, a.reader, followupCall38{"detail", object{"caseId": fmt.Sprint(a.docket.CaseID)}}, 200)
	for _, raw := range detail["items"].([]any) {
		item := raw.(object)
		if fmt.Sprint(item["id"]) == fmt.Sprint(row.ID) {
			return item
		}
	}
	t.Fatal("未回读到工作交接事项")
	return nil
}

// registerWork39 只以正式入口产生的命令和真实工作登记下游意图，不手插命令、报到或查验记录。
func registerWork39(t *testing.T, a *registeredExecution, day string) *ent.HcmPerFollowup {
	t.Helper()
	return registerFixture39(t, a.db.Client, workRequest39(t, a, day))
}

// workRequest39 从真实工作、直授和已落命令还原登记请求。
func workRequest39(t *testing.T, a *registeredExecution, day string) data.FollowupRequest {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	job := db.HcmPerEmployment.Query().OnlyX(ctx)
	person := db.HcmPerPerson.GetX(ctx, job.PersonID)
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.MembershipID(a.docket.OwnerMember), hcmdirectgrant.ItemID("per.handle")).OnlyX(ctx)
	binding := db.HcmPersonBinding.GetX(ctx, g.BindingID)
	cmd := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_ARRIVAL_REPORT"), hcmcommand.ObjectKey(fmt.Sprintf("case:%d", a.docket.CaseID))).Order(ent.Desc(hcmcommand.FieldID)).FirstX(ctx)
	episode := "WORK." + fmt.Sprint(job.ID)
	if job.EpisodeKey != nil {
		episode = *job.EpisodeKey
	}
	// 登记时刻早于领取试算，便于后续领取到已过期的真实尝试。
	from, err := time.Parse(time.DateOnly, day)
	require.NoError(t, err)
	return data.FollowupRequest{Source: perstore.FollowupSource{TenantID: job.TenantID, Episode: episode, Kind: "PAY", Origin: "wage-39"},
		BookID: job.OriginBookID, CaseID: a.docket.CaseID, RevisionID: a.docket.RevisionID, Company: job.EmployerKey, Subject: person.PersonKey,
		EmploymentID: job.ID, OwnerMember: int64(g.MembershipID), Period: orgfacts.Period{From: day, Until: from.AddDate(0, 0, 1).Format(time.DateOnly)},
		Zone: "Asia/Shanghai", Proof: "work-proof-39", Target: "payroll", At: time.Now().UTC().Add(-3 * time.Hour),
		Actor: data.FollowupActor{Member: int64(g.MembershipID), Binding: g.BindingID, Key: binding.PersonKey, Command: cmd.ID}}
}

// registerFixture39 仓储夹具：在独立事务内直接登记一条测试事项，非正式 HTTP 前置链路。
func registerFixture39(t *testing.T, db *ent.Client, q data.FollowupRequest) *ent.HcmPerFollowup {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	var id int64
	err := roles.AttemptTransaction(t.Context(), db, func(tx *ent.Tx) error {
		ids, e := data.RegisterFollowups(ctx, tx, q)
		if e == nil && len(ids) == 1 {
			id = ids[0]
		}
		return e
	}).Err
	require.NoError(t, err)
	return db.HcmPerFollowup.GetX(viewer.NewSystemViewerContext(t.Context()), id)
}

// claimAttempt39 仓储夹具：只做本地领取并让租约到期，不连接外部系统，不代表真实外部送达。
func claimAttempt39(t *testing.T, a *registeredExecution, row *ent.HcmPerFollowup) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	now := time.Now().UTC()
	q := data.DeliveryClaim{DeliveryID: data.DeliveryID{Tenant: row.TenantID, Book: row.BookID, Followup: row.ID},
		At: now.Add(-2 * time.Hour), Until: now.Add(-time.Hour), Authorized: true, CanQuery: true, Deduplicates: true}
	err := roles.AttemptTransaction(ctx, a.db.Client, func(tx *ent.Tx) error {
		l, e := data.ClaimDelivery(ctx, tx, q)
		if e == nil && l.Action != "SEND" {
			return fmt.Errorf("领取动作不符 %s", l.Action)
		}
		return e
	}).Err
	require.NoError(t, err)
}

// followupManualBody39 构造转人工核对请求。
func followupManualBody39(a *registeredExecution, item object) object {
	return object{"caseId": fmt.Sprint(a.docket.CaseID), "followupId": item["id"], "expectedVersion": item["version"],
		"proofRef": "manual-check", "requestId": rand.Text()}
}

// resultBody39 构造人工核对结果请求，空回执字段按协议省略。
func (a *registeredExecution) resultBody39(item object, edit deliveryResult39) object {
	out := object{"caseId": fmt.Sprint(a.docket.CaseID), "followupId": item["id"], "expectedVersion": item["version"], "result": edit.result,
		"proofRef": edit.proof, "requestId": rand.Text()}
	if edit.key != "" {
		out["receiptKey"] = edit.key
	}
	if edit.ref != "" {
		out["receiptRef"] = edit.ref
	}
	return out
}

// checkManualEvidence39 人工核对只记录本地证据，不伪造成功投递，并核对证据归属和命令。
func (a *registeredExecution) checkManualEvidence39(t *testing.T, item object) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDelivery.Query().Where(hcmperdelivery.TenantID(1), hcmperdelivery.FollowupID(mustID38(t, fmt.Sprint(item["id"])))).OnlyX(ctx)
	require.Equal(t, "MANUAL", d.State)
	require.Nil(t, d.ReceiptKey)
	h := db.HcmPerHandoff.Query().Where(hcmperhandoff.TenantID(1), hcmperhandoff.FollowupID(mustID38(t, fmt.Sprint(item["id"])))).OnlyX(ctx)
	require.Equal(t, "MANUAL", h.State)
	a.checkManualCommands39(t, mustID38(t, fmt.Sprint(item["id"])))
}

// checkManualCommands39 转人工与待查分别留下当前责任身份和命令依据。
func (a *registeredExecution) checkManualCommands39(t *testing.T, id int64) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmPerEvidence.Query().Where(hcmperevidence.TenantID(1), hcmperevidence.FollowupID(id),
		hcmperevidence.ProofKind("MANUAL_CHECK")).Order(ent.Desc(hcmperevidence.FieldID)).AllX(ctx)
	require.Len(t, rows, 2)
	// 两次办理应对应两条独立命令，一次批量核对。
	require.Equal(t, 2, db.HcmCommand.Query().Where(hcmcommand.IDIn(rows[0].CommandID, rows[1].CommandID)).CountX(ctx))
	for _, row := range rows {
		require.Positive(t, row.MemberID)
		require.Positive(t, row.BindingID)
		require.NotEmpty(t, row.ActorKey)
		require.Positive(t, row.CommandID)

	}
	var basis map[string]any
	require.NoError(t, json.Unmarshal(rows[0].Basis, &basis))
	require.Equal(t, "RESULT", fmt.Sprint(basis["action"]))
	require.Equal(t, "UNRESOLVED", fmt.Sprint(basis["result"]))
}
