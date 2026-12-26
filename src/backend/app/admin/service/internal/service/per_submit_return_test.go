// 退回、撤回和无人重查均按原规则原修订处理，根单保留在办排他。
package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// returnSample 入职原申请本版同时有新号和编制预留。
func returnSample(t *testing.T) (EntrySubmission, EntryEnd, EntryPool) {
	s, p, _ := submittedSample(t)
	q := EntryEnd{Round: s.Round, Authorized: true, By: p.Sources[0], Action: "RETURN", Reason: "请补齐照片",
		Holds: EntryHolds{Key: s.Round.EntryRevision, Seat: true, Number: true}}
	return s, q, p
}

// TestPER0037Return 退回只退该版尚未转实的预留，新稿不带旧受理及核看。
func TestPER0037Return(t *testing.T) {
	s, q, p := returnSample(t)
	got := s.End(q, p, nil)
	require.Equal(t, "RETURN", got.Action)
	require.Equal(t, "RETURNED", got.Profile.Stage)
	require.Equal(t, q.Holds, got.Release)
	require.True(t, got.KeepOpen)
	require.Equal(t, s.Round.Revision, got.Previous)
	require.Equal(t, int32(3), got.NextNumber)
	// 提交人撤回回到待核验，免占编制、沿用旧号时不释放。
	q.By, q.Action = EntrySource{By: s.Review.Owner}, "WITHDRAW"
	q.Holds.Seat, q.Holds.Number = false, false
	got = s.End(q, p, nil)
	require.Equal(t, "VERIFY", got.Profile.Stage)
	require.True(t, got.KeepOpen)
	require.False(t, got.Release.Seat || got.Release.Number)
}

// TestPER0037Draft 必须取得实际旧终态再在同一事务创建新修订，补件期间不能送审。
func TestPER0037Draft(t *testing.T) {
	s, q, p := returnSample(t)
	s.Profile.PreviousRequired = perstore.CardPhoto
	got := s.End(q, p, nil)
	require.Equal(t, "SUPPLEMENT", got.Profile.Stage)
	owner := flow.Actor{MemberID: 2, BindingID: 3, PersonKey: "hr"}
	old := flow.Revision{Number: s.Round.Number, Version: s.Round.Version + 1, State: "RETURNED", Owner: owner, Submitter: owner,
		Frozen: flow.Basis{RuleID: s.Round.Rule, Steps: 1}, Reason: q.Reason}
	// 复用既有修订迁移，不复用核看、待办代次、提交人或冻结规则。
	draft, err := got.NextDraft(old)
	require.NoError(t, err)
	require.Equal(t, flow.Revision{Number: 3, Version: 1, State: "DRAFT", Owner: owner}, draft)
	old.State = "APPROVED"
	_, err = got.NextDraft(old)
	require.Error(t, err)
}

// TestPER0037Recheck 只有原任务全失权、原规则重查仍无人才能独立退回。
func TestPER0037Recheck(t *testing.T) {
	s, q, p := returnSample(t)
	q.Action = "EXCEPTION_RETURN"
	q.By = EntrySource{By: p.Sources[1].By}
	s.Review.Stage = "APPROVAL_BLOCKED"
	fresh := p
	require.Equal(t, "WAIT", s.End(q, p, nil).Action)
	p.Sources = nil
	require.Equal(t, "WAIT", s.End(q, p, nil).Action)
	lookup := func(EntryRound) EntryPool { return fresh }
	require.Equal(t, "REASSIGN", s.End(q, p, lookup).Action)
	// 处置需重新查原规则，不能用另一个版本的空集合。
	fresh.Sources = nil
	fresh.Round.Rule++
	require.Equal(t, "WAIT", s.End(q, p, lookup).Action)
	fresh.Round = s.Round
	got := s.End(q, p, lookup)
	require.Equal(t, "EXCEPTION_RETURN", got.Action)
	require.Equal(t, q.Holds, got.Release)
}

// TestPER0037Stay 原候选仍有一位或查到合格新人时均不得释放，缺查看资格须先补权限。
func TestPER0037Stay(t *testing.T) {
	s, q, p := returnSample(t)
	q.Action = "EXCEPTION_RETURN"
	s.Review.Stage = "APPROVAL_BLOCKED"
	empty := EntryPool{Round: s.Round, Checked: true}
	lookup := func(EntryRound) EntryPool { return empty }
	require.Empty(t, s.End(q, p, lookup).Release)
	p.Sources = p.Sources[:1]
	require.Empty(t, s.End(q, p, lookup).Release)
	empty.Checked = false
	require.Empty(t, s.End(q, EntryPool{Round: s.Round, Checked: true}, lookup).Release)
}

// TestPER0037Guard 原经办及员工不可自行终止，过期、错版和失权均不得退占。
func TestPER0037Guard(t *testing.T) {
	for _, edit := range []func(*EntryEnd){
		func(q *EntryEnd) { q.By.By.Actor = "subject" }, func(q *EntryEnd) { q.By.By.Actor = "hr" }, func(q *EntryEnd) { q.By.By.Actor = "former" },
		func(q *EntryEnd) { q.Authorized = false }, func(q *EntryEnd) { q.Round.Generation++ }, func(q *EntryEnd) { q.Round.Version++ },
		func(q *EntryEnd) { q.Holds.Key.Revision++ }, func(q *EntryEnd) { q.Reason = "  " }, func(q *EntryEnd) { q.Round.Case++ },
	} {
		s, q, p := returnSample(t)
		s.Review.Stage, q.Action, p.Sources = "APPROVAL_BLOCKED", "EXCEPTION_RETURN", nil
		edit(&q)
		got := s.End(q, p, func(EntryRound) EntryPool { return p })
		require.Empty(t, got.Release)
		require.Zero(t, got.NextNumber)
	}
}

// TestPER0037Withdraw 仅本次提交身份能撤回，旧批准和重送后的新修订不可使用旧请求。
func TestPER0037Withdraw(t *testing.T) {
	s, q, p := returnSample(t)
	q.Action = "WITHDRAW"
	require.Empty(t, s.End(q, p, nil).Release)
	q.By = EntrySource{By: s.Review.Owner}
	q.By.By.Epoch++
	require.Empty(t, s.End(q, p, nil).Release)
	q.By.By = s.Review.Owner
	s.Review.Stage = "PENDING_ARRIVAL"
	require.Empty(t, s.End(q, p, nil).Release)
	s.Review.Stage = "APPROVING"
	s.Round.Revision++
	require.Empty(t, s.End(q, p, nil).Release)
}

// TestPER0037InvalidAction 未知动作名与拒绝结果重名时，也不能给出退占范围。
func TestPER0037InvalidAction(t *testing.T) {
	s, q, p := returnSample(t)
	for _, action := range []string{"DENY", "REASSIGN", "WAIT", "", "APPROVE"} {
		q.Action = action
		got := s.End(q, p, nil)
		require.Empty(t, got.Release)
		require.Zero(t, got.NextNumber)
	}
}

// TestPER0037Resubmit 原审批退回尚未改好、已补后借用原候选或旧修订都不能受理。
func TestPER0037Resubmit(t *testing.T) {
	s, p, available := submitSample(t)
	s.Review.Stage = "RETURNED"
	require.Empty(t, s.Submit(reviewHR(), p, available).Reserve)
	s.Review.Stage = "VERIFY"
	s.Round.Revision++
	s.Round.Number++
	s.Names.Revision++
	require.Empty(t, s.Submit(reviewHR(), p, func(EntryRevision) bool { return true }).Reserve)
	// 只给新修订取一次预留。
	p.Round = s.Round
	require.Equal(t, s.Round.EntryRevision, s.Submit(reviewHR(), p, func(EntryRevision) bool { return true }).Reserve)
}
