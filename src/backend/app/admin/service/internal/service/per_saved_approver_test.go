// 已批改名或证件修正须从原审批回执复核实际审批双方。
package service

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// TestPER0026MissingApprover 即使当前审批人合格，缺原记录也不得办理。
func TestPER0026MissingApprover(t *testing.T) {
	k := newProfileFixture("requestName").scope
	p := ProfileDecision{Field: "NAME", Stage: "APPROVED", Frozen: k, Current: k, Approver: profileGrant("approve", "other")}
	require.Equal(t, "BLOCKED", p.Next())
}

// TestPER0026ApprovalSource 每次续办重新读，缺回执、错修订、跨对象一律停办。
func TestPER0026ApprovalSource(t *testing.T) {
	p := approvedName()
	require.Equal(t, "APPLY", p.Next())
	p.Archive = nil
	require.Equal(t, "BLOCKED", p.Next())
	// 证件不能借用姓名的批准，也不能借其他账套、修订或另一成员的批准。
	for _, edit := range []func(*per.SavedApproval){
		func(r *per.SavedApproval) { r.ID = 0 }, func(r *per.SavedApproval) { r.Key.Kind = "ID" },
		func(r *per.SavedApproval) { r.Key.Tenant++ }, func(r *per.SavedApproval) { r.Key.Book++ },
		func(r *per.SavedApproval) { r.Key.Revision++ }, func(r *per.SavedApproval) { r.Grant.Epoch = 0 },
		func(r *per.SavedApproval) { r.Grant.Works = []int64{2} },
	} {
		saved := savedName()
		edit(&saved)
		p.Archive = approvalArchive{saved}
		require.Equal(t, "BLOCKED", p.Next())
	}
}

// TestPER0026OrderedWorks 代理双方范围次序变化不影响审批，原切片不可原地重排。
func TestPER0026OrderedWorks(t *testing.T) {
	p := approvedName()
	saved := savedName()
	delegateApprover(&saved.Grant)
	delegateApprover(&p.Approver)
	saved.Grant.Works = []int64{3, 2}
	p.Approver.PrincipalWorks = []int64{3, 2}
	p.Archive = approvalArchive{saved}
	require.Equal(t, "APPLY", p.Next())
	require.Equal(t, []int64{3, 2}, saved.Grant.Works)
	require.Equal(t, []int64{3, 2}, p.Approver.PrincipalWorks)
	// 不能顺带放宽实际授权的变化。
	p.Approver.PrincipalWorks = []int64{2, 3, 4}
	require.Equal(t, "BLOCKED", p.Next())
}

// TestPER0026SubmitterChange 提交人代次或委托关系改变后，在审退回，已批准停办。
func TestPER0026SubmitterChange(t *testing.T) {
	for _, edit := range approvalEdits() {
		p := approvedName()
		p.Frozen.Submitter.Epoch = 2
		delegateApprover(&p.Frozen.Submitter)
		p.Current.Submitter = p.Frozen.Submitter
		require.Equal(t, "APPLY", p.Next())
		edit(&p.Current.Submitter)
		require.Equal(t, "BLOCKED", p.Next())
		p.Stage = "REVIEW"
		require.Equal(t, "RETURNED", p.Next())
	}
}

// TestPER0026MissingSubmitterEpoch 两侧都缺代次也不能视为相同。
func TestPER0026MissingSubmitterEpoch(t *testing.T) {
	p := approvedName()
	p.Current.Submitter.Epoch, p.Frozen.Submitter.Epoch = 0, 0
	require.Equal(t, "BLOCKED", p.Next())
}

// TestPER0026DelegatedWorks 代理人另有授权不影响双方已覆盖的工作，不能因此拒办。
func TestPER0026DelegatedWorks(t *testing.T) {
	p := approvedName()
	saved := savedName()
	delegateApprover(&p.Approver)
	delegateApprover(&saved.Grant)
	p.Approver.Works = []int64{2, 3, 4}
	saved.Grant.Works = []int64{2, 3, 4}
	p.Archive = approvalArchive{saved}
	require.Equal(t, "APPLY", p.Next())
}

// savedName 审批时的历史资料单独生成，不从当前候选复制。
func savedName() per.SavedApproval {
	g := profileGrant("approve", "reviewer")
	g.Epoch = 3
	return per.SavedApproval{Key: per.ApprovalKey{Tenant: 1, Book: 3, Revision: 7, Kind: "NAME"}, ID: 1, Grant: g}
}

// approvedName 当前审批人来自另一次读取。
func approvedName() ProfileDecision {
	k := newProfileFixture("requestName").scope
	k.Tenant, k.Book, k.Revision = 1, 3, 7
	g := profileGrant("approve", "reviewer")
	g.Epoch = 3
	return ProfileDecision{Field: "NAME", Stage: "APPROVED", Frozen: k, Current: k, Approver: g, Archive: approvalArchive{savedName()}}
}

// approvalArchive 仅返回先前保存的授权，不接受当前办理人参数。
type approvalArchive struct {
	record per.SavedApproval // 单条已批准记录
}

// ReadApproved 按修订取已存决定。
func (a approvalArchive) ReadApproved(per.ApprovalKey) (per.SavedApproval, error) {
	return a.record, nil
}

// delegateApprover 代理双方在批准时均获完整权限。
func delegateApprover(g *per.ProfileGrant) {
	g.Principal = "principal"
	g.PrincipalWorks = g.Works
	g.Delegation = per.ProfileDelegation{ID: 6, Member: 12, Binding: 13, Epoch: 4, Authority: "role-b"}
}

// approvalEdits 每例独立改变一项身份或授权依据。
func approvalEdits() []func(*per.ProfileGrant) {
	return []func(*per.ProfileGrant){
		func(g *per.ProfileGrant) { g.Actor = "new-person"; g.Member++; g.Binding++ },
		func(g *per.ProfileGrant) { g.Member++ }, func(g *per.ProfileGrant) { g.Binding++ }, func(g *per.ProfileGrant) { g.Epoch++ },
		func(g *per.ProfileGrant) { g.Actor = "other-agent" }, func(g *per.ProfileGrant) { g.Authority = "new" },
		func(g *per.ProfileGrant) { g.Principal = "other-principal" }, func(g *per.ProfileGrant) { g.Delegation.Member++ },
		func(g *per.ProfileGrant) { g.Delegation.Binding++ }, func(g *per.ProfileGrant) { g.Delegation.Epoch++ },
		func(g *per.ProfileGrant) { g.Delegation.Authority = "other" }, func(g *per.ProfileGrant) { g.Delegation.ID++ },
	}
}

// TestPER0026OriginalApprover 换成另一位全权限审批人也必须阻止，办理成功后重试仍核。
func TestPER0026OriginalApprover(t *testing.T) {
	for _, edit := range approvalEdits() {
		p := approvedName()
		record := savedName()
		delegateApprover(&record.Grant)
		delegateApprover(&p.Approver)
		p.Archive = approvalArchive{record}
		require.Equal(t, "APPLY", p.Next())
		// 当前替换者仍有完整授权和回避资格，不能冒充原人。
		edit(&p.Approver)
		require.True(t, p.Current.independent(p.Approver, "approve"))
		require.Equal(t, "BLOCKED", p.Next())
	}
}
