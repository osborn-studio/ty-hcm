// 未到确认由原审批执行命令办理，使用当前核准件和真实到岗、号段记录。
package server_test

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/pkg/entgo/viewer"
)

// waiting43 预留原批准和一名有本店到岗确认权的办理人，核准资料仍有效。
func waiting43(t *testing.T, status string) (*registeredExecution, object) {
	t.Helper()
	a := execution0017(t)
	a.spec["arrivalState"] = status
	authorizeOnboard(t, a.approvalEnv, a.spec)
	reasonVault0016(t, a.officer)
	q := cancel0017(a.ready, "NO_SHOW")
	q["reason"] = "本店已联系本人并核实确实未到"
	return a, q
}

// TestPER0043LiveNoShow 核准件并未取消，一人当次留因即可结束，重传不重复记事实。
func TestPER0043LiveNoShow(t *testing.T) {
	a, q := waiting43(t, "PENDING")
	a.reader.call(t, approvalPath+"preview", q, 403)
	require.Equal(t, "TERMINATED", approvalConfirm(t, a.officer, q)["execution"])
	a.officer.call(t, approvalPath+"change", q, 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmPerArrival.Query().OnlyX(ctx)
	decision := db.HcmPerDecision.Query().OnlyX(ctx)
	// 本店实际确认人、原因、事实和最终封代必须同单同命令。
	require.Equal(t, "NO_SHOW", row.Kind)
	require.Nil(t, row.ActualDay)
	require.Equal(t, decision.MemberID, row.MemberID)
	require.Equal(t, decision.CommandID, row.CommandID)
	require.NotNil(t, decision.ReasonRef)
	require.Equal(t, decision.ReasonRef, row.ReasonRef)
	require.Nil(t, decision.CheckMemberID)
	require.Equal(t, "RELEASED", db.HcmPerSeat.Query().OnlyX(ctx).State)
	require.NotNil(t, db.HcmPerInstruction.Query().OnlyX(ctx).SealedAt)
	require.Zero(t, db.HcmExecution.Query().OnlyX(ctx).AttemptNo)
}

// TestPER0043NoShowConflicts 旧取消依据不能覆盖真实已报到、争议或已核尽号。
func TestPER0043NoShowConflicts(t *testing.T) {
	for _, kind := range []string{"已报到", "报到待核", "争议", "已到核准", "号尽", "旧取消后号尽"} {
		t.Run(kind, func(t *testing.T) {
			status := map[string]string{"已到核准": "ARRIVED", "争议": "DISPUTED", "旧取消后号尽": "CANCELLED"}[kind]
			if status == "" {
				status = "PENDING"
			}
			a, q := waiting43(t, status)
			a.blockAbsence43(t, kind)
			// 预览即拒绝，决定和封代均不发生。
			a.officer.call(t, approvalPath+"preview", q, 409)
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			require.Equal(t, "READY", db.HcmExecution.Query().OnlyX(ctx).State)
			require.Zero(t, db.HcmPerDecision.Query().CountX(ctx))
			require.Nil(t, db.HcmPerInstruction.Query().OnlyX(ctx).SealedAt)
		})
	}
}

// blockAbsence43 在核准件外增加独立事实，验证锁内重读而非只信核准状态。
func (a *registeredExecution) blockAbsence43(t *testing.T, kind string) {
	t.Helper()
	switch kind {
	case "已报到":
		a.inspectOther16(t)
	case "报到待核":
		a.report43(t)
	case "号尽", "旧取消后号尽":
		a.exhausted43(t)
	}
}

// report43 保留未核实的本人报到，不构造已完成的亲验。
func (a *registeredExecution) report43(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := a.before
	c := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_APPROVE")).OnlyX(ctx)
	e := db.HcmExecution.Query().OnlyX(ctx)
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.execute")).OnlyX(ctx)
	db.HcmPerArrival.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(r.ID).SetCaseID(r.CaseID).
		SetMemberID(g.MembershipID).SetBindingID(g.BindingID).SetActorKey("m3").SetCommandID(c.ID).
		SetKind("REPORT").SetEpisodeKey("arrival").SetFactNo(1).SetActualDay(*r.BusinessDate).SetProofRef("reported").SetBasisDigest(e.InputDigest).ExecX(ctx)
}

// exhausted43 锁内查到本公司已确认号尽，必须转独立处置。
func (a *registeredExecution) exhausted43(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	c := db.HcmPerCounter.Query().OnlyX(ctx)
	db.HcmPerSeries.Create().SetTenantID(c.TenantID).SetCompanyKey("co1").SetPrefix("Y").SetCounterID(c.ID).
		SetVerifiedMax(99999).SetMaxIssued(99999).SetPolicyID(c.PolicyID).SetCheckRevisionID(a.before.ID).
		SetCheckedAt(a.before.CreatedAt).SetGeneration(1).SetLastSeq(8).SetState("EXHAUSTED").ExecX(ctx)
}

// TestPER0043NoShowRecheck 预览之后才出现的报到事实或号尽结论也必须阻止提交。
func TestPER0043NoShowRecheck(t *testing.T) {
	for _, kind := range []string{"报到待核", "号尽"} {
		t.Run(kind, func(t *testing.T) {
			a, q := waiting43(t, "PENDING")
			q["proof"] = a.officer.call(t, approvalPath+"preview", q, 200)["proof"]
			q["requestId"] = rand.Text()
			a.blockAbsence43(t, kind)
			a.officer.call(t, approvalPath+"change", q, 409)
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			require.Zero(t, db.HcmPerDecision.Query().CountX(ctx))
			require.Nil(t, db.HcmPerInstruction.Query().OnlyX(ctx).SealedAt)
			require.Equal(t, "READY", db.HcmExecution.Query().OnlyX(ctx).State)
		})
	}
}
