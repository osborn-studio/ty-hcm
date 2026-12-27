// 同时核对 0014 真实办理、0016 接手和 0008 参与人对账。
package server_test

import (
	"os"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0015ParticipantCheck 完成真实登记、送审、核看和终审后，运行 0008 参与人核对。
func TestPER0015ParticipantCheck(t *testing.T) {
	a := approvalAt(t, originalCatalog0015, "4001")
	onboardFixture(t, a)
	draft := a.completeEntry(t, true)
	installPool0015(t, a.fixture)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().OnlyX(ctx)
	ensure(t, issueInput(t, a, r).issue14(ctx, nil))
	d := db.HcmPerDocket.Query().OnlyX(ctx).Update().SetStage("VERIFY").AddVersion(1).SaveX(ctx)
	asset0015(t, a, d)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	completeView0015(t, a, "independent_checker")
	approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
	reconcileParticipants0015(t, a.fixture)
}

// reconcileParticipants0015 试装后不适用 0010 整体盘点入口。只取原只读 SQL 常量，绝不复制查询或改迁移。
func reconcileParticipants0015(t *testing.T, f *fixture) {
	t.Helper()
	db, _ := guardDB14(t, f)
	raw, err := os.ReadFile("../data/migrations/per_work_reconcile.go")
	ensure(t, err)
	_, rest, found := strings.Cut(string(raw), "const workParticipantGaps8 = `")
	query, _, end := strings.Cut(rest, "`")
	if !found || !end || !strings.HasPrefix(query, "WITH RECURSIVE root AS (") || !strings.HasSuffix(query, ") gap") {
		t.Fatal("未取到 0008 参与记录核对语句")
	}
	var n int
	ensure(t, db.QueryRowContext(t.Context(), query, 1).Scan(&n))
	if n != 0 {
		t.Fatalf("参与人缺口 %d", n)
	}
}

// TestPER0015Owner 接手后当前经办能回读原单，原经办即使恢复批准权仍须回避。
func TestPER0015Owner(t *testing.T) {
	a := takeoverFixture(t)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m1"}), 200)
	a.revokeEntry0016(t)
	got := approvalConfirm(t, a.officer, a.in)
	a.checker.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	a.reader.call(t, approvalPath+"preview", approvalAction(got, "SUBMIT"), 403)
	a.checker.call(t, approvalPath+"preview", approvalAction(got, "SUBMIT"), 409)
}

// TestPER0015AfterTakeover 真实接手、重送和审批后，原绑定、现经办、原件和参与证据各归其人。
func TestPER0015AfterTakeover(t *testing.T) {
	a := approvalAt(t, func(items []object) []object { return grantOriginal0015(takeoverItems(items)) }, "4001")
	officer := a.approvalAgent(t, "takeover", "approve")
	reasonVault0016(t, officer)
	perDirect(t, a.fixture, a.account, "entry")
	onboardFixture(t, a)
	draft := a.completeEntry(t, true)
	d := docket0015(t, a, "entry", "registered")
	asset0015(t, a, d)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 取具有批准权的真实接手人，复核接手后审批回避。
	next := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.approve"), hcmdirectgrant.UserID(int64(a.account.(float64)))).OnlyX(ctx)
	q := approvalAction(draft, "TAKEOVER")
	q["takeoverMemberId"], q["reason"] = next.MembershipID, "原经办失去门店范围"
	sample := &takeoverSample{approvalEnv: a, officer: officer, docket: d, before: db.HcmRevision.Query().OnlyX(ctx), in: q}
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m3"}), 200)
	sample.revokeEntry0016(t)
	checkTakeoverApproval0015(t, sample)
}

// checkTakeoverApproval0015 指派人不等于实际接手的经办，审批仍须本人核看。
func checkTakeoverApproval0015(t *testing.T, a *takeoverSample) {
	t.Log("原单接手")
	got := approvalConfirm(t, a.officer, a.in)
	t.Log("新经办重送")
	submitted := approvalConfirm(t, a.checker, approvalAction(got, "SUBMIT"))
	a.checker.call(t, approvalPath+"preview", approvalAction(submitted, "APPROVE"), 403)
	completeView0015(t, a.approvalEnv, "approval_agent")
	approvalConfirm(t, a.officer, approvalAction(submitted, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.GetX(ctx, a.before.ID)
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	if r.SubmitterBindingID == nil || *r.SubmitterBindingID != d.OwnerBindingID || r.OwnerBindingID != a.before.OwnerBindingID || db.HcmExecution.Query().OnlyX(ctx).InitiatorBindingID != d.OwnerBindingID {
		t.Fatal("接手未按当前经办人送审，或改写了原创建人")
	}
	reconcileParticipants0015(t, a.fixture)
}
