// 已批合并和拆回每次办理都核对同一原审批回执。
package directory

import (
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/per"
	"testing"
)

// approvedPair 对两个方向分别建立完整有效的工作、受控材料和清单。
func approvedPair(kind string) ResolutionReview {
	k := resolutionSample()
	k.Step, k.Result = "APPROVED", "PENDING"
	if kind == "SPLIT" {
		k.Kind, k.Maker.Action, k.Approver.Action = kind, kind, "APPROVE_SPLIT"
		k.Submission = submittedPair("SPLIT")
		k.From, k.To = k.To, k.From
		k.Aliases = map[string]string{"current": "former"}
		k.Prior, k.History = k.History, resolutionRows("SPLIT", 11, 12)
		k.Original, k.Traces = k.Traces, []ResolutionTrace{{Table: "CARD", Record: 51, Version: 1, Owner: 12, Root: 12, Usage: "work", Before: 5, After: 7}}
		k.Selected = 0
	}
	return k
}

// TestPER0029MissingApprover 已批缺少冻结事实一律停办。
func TestPER0029MissingApprover(t *testing.T) {
	for _, kind := range []string{"MERGE", "SPLIT"} {
		t.Run(kind, func(t *testing.T) {
			k := approvedPair(kind)
			k.Approver.Actor = "other"
			require.Equal(t, "BLOCKED", k.Review().State)
		})
	}
}

// savedPair 合并和拆回持有不同修订，原授权与当前读数互不引用。
func savedPair(kind string) per.SavedApproval {
	id := int64(7)
	if kind == "SPLIT" {
		id = 8
	}
	g := per.ProfileGrant{Actor: "independent", Member: 2, Binding: 4, Epoch: 3, Authority: "now", Works: []int64{101, 102}, Action: "APPROVE_" + kind}
	return per.SavedApproval{Key: per.ApprovalKey{Tenant: 1, Book: 3, Revision: id, Kind: kind}, ID: 1, Grant: g}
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

// TestPER0029OriginalApprover 两个方向首次办理和确认未生效后重试必须核原人。
func TestPER0029OriginalApprover(t *testing.T) {
	for _, kind := range []string{"MERGE", "SPLIT"} {
		for _, edit := range approvalEdits() {
			k := approvedPair(kind)
			k.Approver.Epoch = 3
			record := savedPair(kind)
			delegateApprover(&record.Grant)
			delegateApprover(&k.Approver)
			k.Archive = approvalArchive{record}
			require.Equal(t, "READY", k.Review().State)
			// 重试只换为另一位独立且具备完整授权的合格处理人。
			k.Result = "NOT_APPLIED"
			edit(&k.Approver)
			require.Equal(t, "BLOCKED", k.Review().State)
			k.Step = "APPROVING"
			require.Equal(t, "READY", k.Review().State)
		}
	}
}
