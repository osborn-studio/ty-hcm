// 姓名和证件修正只到独立审批边界，不在本次提交写现值。
package service

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
)

// TestPER0026Name 改名同时复核证明、持卡人、证件姓名与同名。
func TestPER0026Name(t *testing.T) {
	f := newProfileFixture("requestName")
	s := ProfileService{Repo: f, Rules: f}
	in := Correction{Field: "NAME", Value: " 合成新名 ", Reason: "核名"}
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, in))
	f.scope.Checks = IdentityChecks{ProofRef: 1, DocumentName: true, MatchClear: true}
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, in))
	// 核持卡人后仍需重新查重。
	f.scope.Checks.Holder = true
	f.scope.Checks.MatchClear = false
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, in))
	f.scope.Checks.MatchClear = true
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, in))
	require.Len(t, f.saved, 1)
	require.Equal(t, "SUBMIT", f.saved[0].Decision)
	require.Equal(t, "合成新名", f.saved[0].Value)
}

// TestPER0026Document 合成地区样例检查闰日、末位、重复和过期核实。
func TestPER0026Document(t *testing.T) {
	f := newProfileFixture("requestIdentity")
	f.scope.Checks = IdentityChecks{ProofRef: 2, Verified: true, MatchClear: true, EffectiveDay: "2026-12-26", ValidThrough: "2026-12-25"}
	s := ProfileService{Repo: f, Rules: f}
	in := Correction{Field: "ID", Kind: "CN_ID", Value: "990001200002290016", Reason: "换证"}
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, in))
	f.scope.Checks.ExpiryProof = 5
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, in))
	// 日期不合法但校验码匹配，仍然必须拒绝。
	for _, bad := range []string{"990001200102290013", "990001200002290010", "0001", "99000120000229001A"} {
		in.Value = bad
		require.Error(t, s.Change(t.Context(), &ent.Tx{}, in))
	}
	require.Len(t, f.saved, 1)
	require.Equal(t, "SUBMIT", f.saved[0].Decision)
}

// TestPER0026Other 未知证件类别与命中他人档案不得提交。
func TestPER0026Other(t *testing.T) {
	f := newProfileFixture("requestIdentity")
	f.scope.Checks = IdentityChecks{ProofRef: 2, Verified: true, EffectiveDay: "2026-12-26", ValidThrough: "2026-12-26"}
	s := ProfileService{Repo: f, Rules: f}
	in := Correction{Field: "ID", Kind: "OTHER", Value: "00123", Reason: "补件"}
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, in))
	f.scope.Checks.MatchClear = true
	require.NoError(t, s.Change(t.Context(), &ent.Tx{}, in))
	in.Kind = "UNKNOWN"
	require.Error(t, s.Change(t.Context(), &ent.Tx{}, in))
	require.Equal(t, "00123", f.saved[0].Value)
}

// TestPER0026Decision 变权退回，批准后受阻，未知只查，未重核审批双方不能写。
func TestPER0026Decision(t *testing.T) {
	k := newProfileFixture("requestName").scope
	p := ProfileDecision{Field: "NAME", Frozen: k, Current: k, Approver: profileGrant("approve", "reviewer"), Stage: "APPROVED"}
	require.Equal(t, "APPLY", p.Next())
	p.Approver.Actor = k.Submitter.Actor
	require.Equal(t, "BLOCKED", p.Next())
	p.Approver.Actor = "reviewer"
	p.Current.Submitter.Authority = "regranted"
	require.Equal(t, "BLOCKED", p.Next())
	p.Stage = "REVIEW"
	require.Equal(t, "RETURNED", p.Next())
	p.Stage = "UNKNOWN"
	require.Equal(t, "QUERY", p.Next())
}
