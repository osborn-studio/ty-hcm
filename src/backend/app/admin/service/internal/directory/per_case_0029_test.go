// 两份档案核归属，只处理受控材料结论，未核授权不能继续。
package directory

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
	"time"
)

// resolutionSample 合成跨公司现职和离职各一份，卡只在现职生效。
func resolutionSample() ResolutionReview {
	at := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	left := ResolutionFile{ID: 11, Key: "former", Document: 31, Use: "AVAILABLE", Authorized: true, Viewed: true, Correct: true,
		Verified: true, Confirmed: true, ValidUntil: at.Add(time.Hour), Jobs: []ResolutionJob{{ID: 101, Company: "A", Owner: 21, From: "2025-01-01", Until: "2026-01-01"}}}
	right := ResolutionFile{ID: 12, Key: "current", Document: 32, Use: "AVAILABLE", Authorized: true, Viewed: true, Correct: true,
		Verified: true, Confirmed: true, CurrentID: true, Card: 51, CardBasis: "equal", Jobs: []ResolutionJob{{ID: 102, Company: "B", Owner: 22, From: "2025-10-01", Active: true}}}
	maker := per.ProfileGrant{Member: 1, Binding: 3, Epoch: 2, Actor: "maker", Action: "MERGE", Authority: "now", Works: []int64{101, 102}}
	approver := per.ProfileGrant{Member: 2, Binding: 4, Actor: "independent", Action: "APPROVE_MERGE", Authority: "now", Works: []int64{101, 102}}
	return ResolutionReview{Tenant: 1, Book: 3, Kind: "MERGE", Step: "APPROVING", At: at, From: right, To: left, Selected: 32,
		Traces: []ResolutionTrace{{Table: "CARD", Record: 51, Version: 1, Owner: 12, Root: 11, Usage: "work", Before: 4, After: 5}},
		Maker:  maker, Submission: submittedPair("MERGE"), Approver: approver, Handlers: []string{"prior"}, clearance: clearPair, History: resolutionRows("MERGE", 12, 11)}
}

// resolutionRows 原归属清单的工作、账号和交接均须能逐项还原。
func resolutionRows(kind string, from, to int64) []*ent.HcmPerResolution {
	var rows []*ent.HcmPerResolution
	for i, typ := range []string{"EMPLOYMENT", "BINDING", "HANDOFF"} {
		r := &ent.HcmPerResolution{TenantID: 1, BookID: 3, Kind: kind, TargetType: typ, TargetKey: "key", OldPersonID: &from, NewPersonID: &to,
			RevisionID: 7, Ordinal: int32(i + 1), BeforeRef: "before", AfterRef: "after", ProofRef: "ok"}
		if kind == "SPLIT" {
			r.RevisionID, r.BeforeRef, r.AfterRef = 8, "after", "restored"
		}
		rows = append(rows, r)
	}
	return rows
}

// TestPER0029Merge 保留已离职档案不能覆盖现卡或自动延长历史原件。
func TestPER0029Merge(t *testing.T) {
	k := resolutionSample()
	p := k.Review()
	require.Equal(t, "READY", p.State)
	require.Equal(t, int64(51), p.Card)
	require.Equal(t, map[string]int64{"A": 21, "B": 22}, p.CompanyOwners)
	require.True(t, p.RevokeAccess && p.CorrectionOnly && !p.MissingID)
	k.Selected = 31
	require.True(t, k.Review().MissingID)
	k.Selected = 90
	require.Equal(t, "VERIFY", k.Review().State)
	k.Selected = 0
	require.Equal(t, "VERIFY", k.Review().State)
}

// TestPER0029Blocked 同公司在职、冲突卡、缺接管、再次合并或在办冲突都停止。
func TestPER0029Blocked(t *testing.T) {
	for _, edit := range []func(*ResolutionReview){
		func(k *ResolutionReview) {
			k.To.Jobs[0] = ResolutionJob{ID: 101, Company: "B", From: "2026-01-01", Owner: 21, Active: true}
		},
		// 不同的两张在用卡须另走换卡流程。
		func(k *ResolutionReview) {
			k.To.Jobs[0].Active = true
			k.To.Jobs[0].Until = ""
			k.To.Card = 53
			k.To.CardBasis = "another"
		},
		func(k *ResolutionReview) { k.clearance = unresolvedPair }, func(k *ResolutionReview) { k.Aliases = map[string]string{"alias": "former"} },
		func(k *ResolutionReview) { k.clearance = conflictingPair }, func(k *ResolutionReview) { k.History[1].NewPersonID = &k.From.ID },
	} {
		k := resolutionSample()
		edit(&k)
		require.Equal(t, "BLOCKED", k.Review().State)
	}
}

// TestPER0029Authority 两边授权不能拼接，代理双方排除本人和历任经办。
func TestPER0029Authority(t *testing.T) {
	for _, edit := range []func(*ResolutionReview){
		func(k *ResolutionReview) { k.Maker.Works = []int64{101} },
		func(k *ResolutionReview) { k.Approver.Works = []int64{102} },
		func(k *ResolutionReview) { k.Approver.Actor = "prior" },
		func(k *ResolutionReview) { k.Maker.Actor = "current" },
		// 代理不能代替经办人核准自己的单据。
		func(k *ResolutionReview) {
			k.Approver.Principal = "maker"
			k.Approver.PrincipalWorks = []int64{101, 102}
		},
		func(k *ResolutionReview) { k.To.Authorized = false },
	} {
		k := resolutionSample()
		edit(&k)
		require.Equal(t, ResolutionPlan{State: "TRANSFER"}, k.Review())
	}
}

// TestPER0029Expired 过期前退回，批准后未知只查，明确未生效且旧尝试关闭才可独立处置。
func TestPER0029Expired(t *testing.T) {
	k := resolutionSample()
	k.At = k.To.ValidUntil
	k.Selected = 31
	require.Equal(t, "RETURN", k.Review().State)
	// 已批单先确认是否已有有效结果。
	k.Step, k.Result = "APPROVED", "UNKNOWN"
	k.Approver.Epoch, k.Archive = 3, approvalArchive{savedPair("MERGE")}
	require.Equal(t, "QUERY", k.Review().State)
	k.Result = "NOT_APPLIED"
	require.Equal(t, "BLOCKED", k.Review().State)
	k.Closed = true
	require.Equal(t, "TERMINATION_REVIEW", k.Review().State)
	k.Result = "APPLIED"
	require.Equal(t, "KEEP", k.Review().State)
	k.Result = "NOT_APPLIED"
	k.At = k.At.Add(-time.Minute)
	k.Approver.Authority = ""
	require.Equal(t, "BLOCKED", k.Review().State)
}

// TestPER0029Split 拆回只按原清单，生效后有新事实不得拆分。
func TestPER0029Split(t *testing.T) {
	k := resolutionSample()
	k.Kind, k.Maker.Action, k.Approver.Action = "SPLIT", "SPLIT", "APPROVE_SPLIT"
	k.Submission = submittedPair("SPLIT")
	k.From, k.To = k.To, k.From
	k.Aliases = map[string]string{"current": "former"}
	// 按原核准清单逐行反向接续。
	k.Prior, k.History = k.History, resolutionRows("SPLIT", 11, 12)
	k.Original, k.Traces = k.Traces, []ResolutionTrace{{Table: "CARD", Record: 51, Version: 1, Owner: 12, Root: 12, Usage: "work", Before: 5, After: 7}}
	k.Selected = 0
	p := k.Review()
	require.Equal(t, "READY", p.State)
	require.True(t, p.RevokeAccess && p.CorrectionOnly)
	k.clearance = changedPair
	require.Equal(t, "BLOCKED", k.Review().State)
	k.clearance = clearPair
	k.History[0].TargetKey = "someone-else"
	require.Equal(t, "BLOCKED", k.Review().State)
}
