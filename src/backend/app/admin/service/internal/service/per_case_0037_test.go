// 以本次修订、原审批规则、当前核验及授权范围判定是否准许送审。
package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/perstore"
)

// submitSample 代录材料齐全并逐项核验，尚未获得本人认可，可送审但不能代替到岗确认。
func submitSample(t *testing.T) (EntrySubmission, EntryPool, EntryQuota) {
	v, _, _ := arrivalSample()
	key := EntryRevision{Scope: v.Key.Scope, Case: v.Key.Case, Revision: v.Key.Revision}
	round := EntryRound{EntryRevision: key, Number: 2, Version: 8, Rule: 9}
	r := verifiedSample(t)
	names := perstore.CandidateSet{Tenant: 1, Book: 2, Revision: key.Revision, Epoch: 1, Binding: r.Owner.Binding,
		Subject: v.Subject, Handlers: []string{"hr", "former"}, Basis: "match-2"}
	// 两位独立候选，只有第二位有权看完整证件。
	a := ReviewStamp{Member: 8, Binding: 18, Epoch: 1, Actor: "one", Authority: "access-1"}
	b := ReviewStamp{Member: 9, Binding: 19, Epoch: 2, Actor: "two", Authority: "access-2"}
	pool := EntryPool{Round: round, Checked: true, Sources: []EntrySource{{By: a}, {By: b, Set: "both-sides"}}}
	s := EntrySubmission{Round: round, Review: r, Names: names, Arrangements: true}
	quota := func(q EntryRevision) bool { return q == key }
	return s, pool, quota
}

// TestPER0037Submit 一人获准看完整原件即可，缺原件资格不得占号额。
func TestPER0037Submit(t *testing.T) {
	s, pool, quota := submitSample(t)
	got := s.Submit(reviewHR(), pool, quota)
	require.Equal(t, "SUBMIT", got.Action)
	require.Equal(t, s.Round.EntryRevision, got.Reserve)
	require.Equal(t, "本人未确认", got.Confirmation)
	pool.Sources[1].Set = ""
	got = s.Submit(reviewHR(), pool, quota)
	require.Equal(t, "NO_VIEWER", got.Action)
	require.Empty(t, got.Reserve)
	pool.Sources = nil
	require.Equal(t, "NO_APPROVER", s.Submit(reviewHR(), pool, quota).Action)
}

// TestPER0037Candidate 必看资格不能借用旧规则、其他修订、代理或经办人本人的权限。
func TestPER0037Candidate(t *testing.T) {
	for _, edit := range []func(*EntryPool){
		func(p *EntryPool) { p.Round.Rule++ }, func(p *EntryPool) { p.Round.Number++ }, func(p *EntryPool) { p.Round.Revision++ },
		func(p *EntryPool) { p.Sources[1].By.Actor = "subject" }, func(p *EntryPool) { p.Sources[1].By.Actor = "hr" },
		func(p *EntryPool) { p.Sources[1].By.Actor = "alias" }, func(p *EntryPool) { p.Sources[1].By.Epoch = 0 },
		func(p *EntryPool) { p.Checked = false }, func(p *EntryPool) { p.Sources[1].Set = "  " },
	} {
		s, pool, quota := submitSample(t)
		s.Names.Aliases = map[string]string{"alias": "former"}
		edit(&pool)
		got := s.Submit(reviewHR(), pool, quota)
		require.NotEqual(t, "SUBMIT", got.Action)
		require.Empty(t, got.Reserve)
	}
}

// TestPER0037Readiness 在职范围、核验、查重或用工安排失效都要先补核。
func TestPER0037Readiness(t *testing.T) {
	for _, edit := range []func(*EntrySubmission){
		func(s *EntrySubmission) { s.Profile.WasShared = true }, func(s *EntrySubmission) { s.Profile.CardPending = true },
		func(s *EntrySubmission) { s.Profile.Missing = perstore.IDPhoto }, func(s *EntrySubmission) { s.Review.Stage = "SUPPLEMENT" },
		func(s *EntrySubmission) { delete(s.Review.Results, "bank.photo") }, func(s *EntrySubmission) { s.Arrangements = false },
		func(s *EntrySubmission) { s.Review.Answer.State = "CHECK" }, func(s *EntrySubmission) { s.Names.Unresolved = true },
		func(s *EntrySubmission) { s.Names.Binding++ }, func(s *EntrySubmission) { s.Names.Revision++ },
	} {
		s, pool, quota := submitSample(t)
		edit(&s)
		got := s.Submit(reviewHR(), pool, quota)
		require.NotEqual(t, "SUBMIT", got.Action)
		require.Empty(t, got.Reserve)
	}
}

// TestPER0037Holds 无论是否免占，均须向同一修订核准编制和工号，失败保留核验。
func TestPER0037Holds(t *testing.T) {
	s, pool, _ := submitSample(t)
	require.Empty(t, s.Submit(reviewHR(), pool, nil).Reserve)
	a := reviewHR()
	a.Handle = false
	require.Empty(t, s.Submit(a, pool, func(EntryRevision) bool { return true }).Reserve)
	// 原有核验仍可用于同次重试。
	got := s.Submit(reviewHR(), pool, func(EntryRevision) bool { return false })
	require.Equal(t, "WAIT_QUOTA", got.Action)
	require.Empty(t, got.Reserve)
	require.True(t, s.Review.Ready())
}
