// 同名整组核对只使用合成候选、授权和已核证据的引用。
package perstore

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// nameSet 合成一位有原件和一位已清件的候选。
func nameSet() CandidateSet {
	return CandidateSet{Tenant: 1, Book: 2, Revision: 3, Epoch: 9, Binding: 11, Basis: "basis-v1", Subject: "applicant",
		Handlers: []string{"maker", "former"}, Roster: []string{"other"}, Aliases: map[string]string{"old": "other"},
		Rows: []Candidate{
			{ID: 1, Root: 1, Version: 1, RootVersion: 1, Person: "A", Owner: "A", Visible: true, Photo: "AVAILABLE", Works: []int64{1}},
			{ID: 2, Root: 2, Version: 1, RootVersion: 1, Person: "B", Owner: "B", Visible: true, Photo: "PURGED", Works: []int64{2}},
		}}
}

// nameChecks 资格与核验凭据应由待办池和核看记录分别重建。
func nameChecks(s CandidateSet) []NameCheck {
	g := per.ProfileGrant{Actor: "checker", Member: 5, Binding: 6, Action: "checkName", Authority: "v1", Works: []int64{1, 2}}
	a := NameCheck{Candidate: 1, Set: s.Digest(), Version: 1, Grant: g, Source: "v1", Bound: 6, Proof: 11, Reason: 12,
		Verdict: "DIFFERENT", NewID: true, Allowed: true, Viewed: true}
	b := a
	b.Candidate, b.Proof, b.Viewed = 2, 21, false
	b.MissingProof, b.Marker, b.Register, b.History = true, true, true, true
	return []NameCheck{a, b}
}

// TestPER0028Match 同一根的别名仍沿原档，多根和隐藏命中不投影任何人数。
func TestPER0028Match(t *testing.T) {
	s := nameSet()
	require.Equal(t, "CANDIDATES", s.Project().State)
	s.Rows[0].Strong = true
	require.Equal(t, MatchProjection{State: "PENDING"}, s.Project())
	// 多个标记指向同根才可沿用原档。
	s.Rows[1].Strong = true
	require.Equal(t, MatchProjection{State: "PENDING"}, s.Project())
	s.Rows[1].Root, s.Rows[1].Owner = 1, "A"
	require.Equal(t, MatchProjection{State: "UNIQUE", Root: 1}, s.Project())
	s.Rows[1].Visible = false
	require.Equal(t, MatchProjection{State: "PENDING"}, s.Project())
	s.Rows = nil
	require.Equal(t, "NONE", s.Project().State)
	s.Unresolved = true
	require.Equal(t, "PENDING", s.Project().State)
}

// TestPER0028Excluded 只核第一人也要排除另一人、全组名单、历任经办及其代理。
func TestPER0028Excluded(t *testing.T) {
	s := nameSet()
	a := nameChecks(s)[0]
	require.Equal(t, "DIFFERENT", s.Check(a))
	for _, who := range []string{"applicant", "former", "maker", "other", "old", "A", "B"} {
		bad := a
		bad.Grant.Actor = who
		require.Equal(t, "TRANSFER", s.Check(bad))
		bad.Grant.Actor, bad.Grant.Principal, bad.Grant.PrincipalWorks = "checker", who, []int64{1, 2}
		require.Equal(t, "TRANSFER", s.Check(bad))
	}
	a.Grant.Authority = "revoked"
	require.Equal(t, "TRANSFER", s.Check(a))
}

// TestPER0028Proof 查不到、无权、待查不能借用缺图规则。
func TestPER0028Proof(t *testing.T) {
	s := nameSet()
	cs := nameChecks(s)
	cs[0].Allowed = false
	require.Equal(t, "TRANSFER", s.Check(cs[0]))
	// 逐项去除缺件替代证据，确认不能认定异人。
	for _, edit := range []func(*NameCheck){
		func(k *NameCheck) { k.NewID = false }, func(k *NameCheck) { k.Marker = false }, func(k *NameCheck) { k.History = false },
		func(k *NameCheck) { k.Register = false }, func(k *NameCheck) { k.MissingProof = false }, func(k *NameCheck) { k.Reason = 0 },
	} {
		bad := cs[1]
		edit(&bad)
		require.Equal(t, "SUPPLEMENT", s.Check(bad))
	}
	s.Rows[1].Photo = "SEALED"
	require.Equal(t, "VERIFY", s.Check(nameChecks(s)[1]))
	s.Rows[1].Photo = "NEVER"
	require.Equal(t, "DIFFERENT", s.Check(nameChecks(s)[1]))
}

// TestPER0028Resume 不能漏核或重复核，批准后只补核实依据，保留原查验步骤。
func TestPER0028Resume(t *testing.T) {
	s := nameSet()
	cs := nameChecks(s)
	require.Equal(t, "PENDING_ARRIVAL", s.Resume(cs, "PENDING_ARRIVAL"))
	require.Equal(t, "BLOCKED", s.Resume(cs, "BLOCKED"))
	require.Equal(t, "REVIEW", s.Resume(cs[:1], "VERIFY"))
	require.Equal(t, "REVIEW", s.Resume([]NameCheck{cs[0], cs[0]}, "VERIFY"))
	cs[1].Verdict = "SAME"
	require.Equal(t, "VERIFY_ID", s.Resume(cs, "PENDING_ARRIVAL"))
	cs[1].Verdict = "DIFFERENT"
	cs[1].Grant.Binding++
	require.Equal(t, "TRANSFER", s.Resume(cs, "VERIFY"))
}

// TestPER0028Stale 名字、候选、接手、换绑、旧归属任何一处改变都重核。
func TestPER0028Stale(t *testing.T) {
	for _, edit := range []func(*CandidateSet){
		func(s *CandidateSet) { s.Rows = append(s.Rows, Candidate{ID: 3}) },
		func(s *CandidateSet) { s.Rows[0].Version++ }, func(s *CandidateSet) { s.Rows[1].RootVersion++ },
		func(s *CandidateSet) { s.Epoch++ }, func(s *CandidateSet) { s.Basis = "updated" },
		func(s *CandidateSet) { s.Handlers = append(s.Handlers, "takeover") }, func(s *CandidateSet) { s.Binding++ },
	} {
		// 原组任一依赖失效都要逐项重核。
		s := nameSet()
		a := nameChecks(s)[0]
		edit(&s)
		require.Equal(t, "STALE", s.Check(a))
	}
	s := nameSet()
	old := s.Digest()
	s.Rows[0], s.Rows[1] = s.Rows[1], s.Rows[0]
	require.Equal(t, old, s.Digest())
}
