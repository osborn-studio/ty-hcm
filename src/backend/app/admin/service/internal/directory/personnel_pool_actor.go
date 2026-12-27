// 来源绑定原直接授权或实办委托，重试也须证明当时使用的同一行。
package directory

import (
	"encoding/json"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// poolResult 在任务中保留原分派摘要、胜者来源和已核验的请求证明。
type poolResult struct {
	Pool     int64           // 已抢占来源编号。
	Proof    string          // 本次提交已比对的预览摘要。
	Dispatch json.RawMessage // 原规则和首派时的候选摘要。
}

// poolSource 委托人的审批资格和受托人的独立授权均纳入证明，不用当前时间代替授权版。
func (t *approvalTicket) poolSource(n flow.Node, c flow.Candidate, pair grantPair) poolAssignment {
	row := pair[0]
	s := poolAssignment{PoolSource: flow.PoolSource{Candidate: c, Key: poolSourceKey(row.row), Generation: 1}}
	var principal []scopeproof.Row
	if c.Delegation != nil {
		id := t.delegationID(c)
		if id <= 0 || t.delegationVersions[id] <= 0 {
			return poolAssignment{}
		}
		refs := pair.references()
		s.Key, s.Pair = fmt.Sprintf("delegate:%d:%d", id, t.delegationVersions[id]), &refs
		principal = []scopeproof.Row{pair[1].row}
	}
	// 只绑定被选中的原始行，其他授权顺序和无关变动不影响原件凭证。
	s.Basis = orgDigest(t.fixed.row.ID, n, c, s.Key, row.row, principal)
	if row.original && (c.Delegation == nil || pair.canView()) {
		p := t.pool
		s.ViewSet = orgDigest(s.Basis, p.fields.Company, p.fields.Store, p.docket.RevisionID)
	}
	return s
}

// poolActor 绑定实际人及来源行。迟到请求仍交给原版本检查，不能保存其意见。
func (t *approvalTicket) poolActor(q *api.PersonnelApprovalAction, key string) (string, error) {
	p := t.pool
	if q.Proof != "" {
		if result, err := t.replayActor(q, key); err != nil || result != "" {
			return result, err
		}
	}
	if p.chosen != nil {
		return fmt.Sprintf("%s:pool:%d", key, p.chosen.ID), nil
	}
	return key, nil
}

// recheckWinner 重查受理时已关闭的那份授权，其他账号和来源不能代查。
func (t *approvalTicket) recheckWinner(a *ent.HcmTask, id int64, action string) bool {
	if valueOf(a.AssigneeBindingID) != t.me.BindingID || a.StepNo < 1 || int(a.StepNo) > len(t.pool.routes) {
		return false
	}
	if action == "RETURN" && !t.permit(t.me, "return", a.NodeCode, "PENDING") {
		return false
	}
	// 取原始委托和现时资格完全一致的一条。
	for _, row := range t.pool.stored[a.ID] {
		if row.ID != id || row.ClosedAt == nil || row.Generation != a.Generation {
			continue
		}
		for _, s := range t.pool.routes[a.StepNo-1] {
			if s.Candidate.Assignee == workActor(t.me) && s.matches(row) && valueOf(a.DelegationID) == t.delegationID(s.Candidate) {
				return true
			}
		}
	}
	return false
}

// replayActor 只有原办理人持有同代证明并仍具资格，才能按原池来源回查。
func (t *approvalTicket) replayActor(q *api.PersonnelApprovalAction, key string) (string, error) {
	for _, task := range t.tasks {
		if valueOf(task.HandledBy) != int64(t.Actor.UserID) || task.Generation != q.Generation {
			continue
		}
		var result poolResult
		if json.Unmarshal(task.Resolution, &result) != nil || result.Proof != q.Proof {
			continue
		}
		// 命中同代证明后仍须复查实办人当时使用的候选来源。
		if !t.recheckWinner(task, result.Pool, q.Action) {
			return "", ErrForbidden
		}
		t.pool.replay = task
		return fmt.Sprintf("%s:pool:%d", key, result.Pool), nil
	}
	return "", nil
}
