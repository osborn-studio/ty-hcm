// 入职批准需要实际审批人逐件核看，审批完毕后的新同名只能补核。
package service

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// entryViews 仅模拟 0021 按原任务及版本回读的核看记录。
type entryViews struct {
	archived EntryViewReceipt // 已保存证据
	failed   bool             // 查询中断
}

// ReadEntryView 使用原始凭据返回，不能照抄调用方的本次查询条件。
func (f entryViews) ReadEntryView(EntryViewKey) (EntryViewReceipt, error) {
	if f.failed {
		return EntryViewReceipt{}, errors.New("模拟核看记录暂不可读")
	}
	return f.archived, nil
}

// submittedSample 一份已提交修订，具有两个审批来源。
func submittedSample(t *testing.T) (EntrySubmission, EntryPool, entryViews) {
	s, p, _ := submitSample(t)
	s.Review.Stage = "APPROVING"
	s.Round.Task, s.Round.Generation = 42, 1
	p.Round = s.Round
	p.Sources[0].Pool, p.Sources[1].Pool = 11, 12
	k := EntryViewKey{Round: s.Round, Source: p.Sources[1]}
	r := EntryViewReceipt{Key: k, ID: 45, Purpose: "APPROVAL", Authorized: true, Delivered: true, Displayed: true}
	return s, p, entryViews{archived: r}
}

// TestPER0037Approval 仅有照片权限没有实际核看，或借别人读过的照片都不能同意。
func TestPER0037Approval(t *testing.T) {
	s, p, f := submittedSample(t)
	a := p.Sources[1]
	require.False(t, s.MayApprove(a, p, nil))
	require.True(t, s.MayApprove(a, p, f))
	require.False(t, s.MayApprove(p.Sources[0], p, f))
	// 同样有核看资格的另一个人也不能沿用已存证据。
	p.Sources[0].Set = a.Set
	require.False(t, s.MayApprove(p.Sources[0], p, f))
	p.Sources = p.Sources[:1]
	require.False(t, s.MayApprove(a, p, f))
}

// TestPER0037Proof 缺任一步、预览、旧件、重派、重送和角色换绑一律拒绝。
func TestPER0037Proof(t *testing.T) {
	for _, edit := range []func(*EntryViewReceipt){
		func(r *EntryViewReceipt) { r.ID = 0 }, func(r *EntryViewReceipt) { r.Authorized = false }, func(r *EntryViewReceipt) { r.Delivered = false },
		func(r *EntryViewReceipt) { r.Displayed = false }, func(r *EntryViewReceipt) { r.Purpose = "PREVIEW" }, func(r *EntryViewReceipt) { r.Key.Round.Revision++ },
		func(r *EntryViewReceipt) { r.Key.Round.Task++ }, func(r *EntryViewReceipt) { r.Key.Round.Generation++ }, func(r *EntryViewReceipt) { r.Key.Round.Scope.Book++ },
		func(r *EntryViewReceipt) { r.Key.Source.By.Binding++ }, func(r *EntryViewReceipt) { r.Key.Source.By.Authority = "revoked" },
		func(r *EntryViewReceipt) { r.Key.Source.Pool++ }, func(r *EntryViewReceipt) { r.Key.Source.Set = "old-set" },
	} {
		s, p, f := submittedSample(t)
		edit(&f.archived)
		require.False(t, s.MayApprove(p.Sources[1], p, f))
	}
}

// TestPER0037DecisionChange 审批时重新检查新资料、异议和逐件核验。
func TestPER0037DecisionChange(t *testing.T) {
	s, p, f := submittedSample(t)
	a := p.Sources[1]
	f.failed = true
	require.False(t, s.MayApprove(a, p, f))
	f.failed = false
	s.Profile.Changed = perstore.IDValue
	require.False(t, s.MayApprove(a, p, f))
	s.Profile.Changed = 0
	s.Review.Answer.State = "CHECK"
	require.False(t, s.MayApprove(a, p, f))
	s.Review.Answer.State = ""
	delete(s.Review.Results, "identity.photo")
	require.False(t, s.MayApprove(a, p, f))
}

// signedEntry 从原批准归档和本次实时资格分别取审批人。
func signedEntry(s EntrySubmission) (approvalArchive, per.ProfileGrant) {
	k := s.Round
	g := per.ProfileGrant{Actor: "two", Member: 9, Binding: 19, Epoch: 2, Action: "approveEntry", Authority: "access-2"}
	key := per.ApprovalKey{Tenant: k.Scope.Tenant, Book: k.Scope.Book, Revision: k.Revision, Kind: "PER_ENTRY"}
	return approvalArchive{record: per.SavedApproval{ID: 22, Grant: g, Key: key}}, g
}

// TestPER0037NewName 新同名复用整组独立核对，不把同名核清当作批准或亲验。
func TestPER0037NewName(t *testing.T) {
	s, _, _ := submittedSample(t)
	s.Review.Stage = "PENDING_ARRIVAL"
	archive, g := signedEntry(s)
	require.Equal(t, "PENDING_ARRIVAL", s.AfterApproval(archive, g))
	s.Names.Rows = []perstore.Candidate{{ID: 31, Version: 1, Person: "other", Root: 31, RootVersion: 1, Owner: "other", Visible: true, Photo: "AVAILABLE", Works: []int64{1}}}
	require.Equal(t, "REVIEW", s.AfterApproval(archive, g))
	// 另一位独立 HR 核清异人后直接回待到岗，不能自动执行。
	h := per.ProfileGrant{Member: 7, Binding: 9, Actor: "checker", Action: "checkName", Authority: "current", Works: []int64{1}}
	s.Checks = []perstore.NameCheck{{Grant: h, Candidate: 31, Version: 1, Set: s.Names.Digest(), Bound: 9, Source: "current", Verdict: "DIFFERENT", Proof: 7, Reason: 8, Allowed: true, NewID: true, Viewed: true}}
	require.Equal(t, "PENDING_ARRIVAL", s.AfterApproval(archive, g))
	s.Checks[0].Verdict = "SAME"
	require.Equal(t, "VERIFY_ID", s.AfterApproval(archive, g))
	s.Checks[0].Grant.Actor = "former"
	require.Equal(t, "TRANSFER", s.AfterApproval(archive, g))
}

// TestPER0037OriginalApproval 换审批人、资格丢失或没有原记录时不得恢复。
func TestPER0037OriginalApproval(t *testing.T) {
	s, _, _ := submittedSample(t)
	s.Review.Stage = "PENDING_ARRIVAL"
	archive, g := signedEntry(s)
	require.Equal(t, "WAIT", s.AfterApproval(nil, g))
	g.Binding++
	require.Equal(t, "WAIT", s.AfterApproval(archive, g))
	g.Binding--
	s.Review.Stage = "CANCELLED"
	require.Equal(t, "WAIT", s.AfterApproval(archive, g))
}
