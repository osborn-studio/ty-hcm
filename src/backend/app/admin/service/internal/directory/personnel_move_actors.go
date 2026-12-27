// 到期确认和受阻恢复均须重验原提交人与调薪批准人，不能换一位仍有权者代替。
package directory

import (
	"encoding/json"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
)

// salaryActors 只承认冻结修订最后一代已办任务及其选中的真实授权。
func (t *entryExecution) salaryActors() (bool, error) {
	if t.pool == nil || len(t.tasks) == 0 {
		return false, ErrConflict
	}
	a := t.tasks[len(t.tasks)-1]
	var result poolResult
	if !a.PoolMode || a.RevisionID != t.row.ID || a.State != "APPROVED" || a.NodeCode != "approve" || a.HandledBy == nil || json.Unmarshal(a.Resolution, &result) != nil {
		return false, ErrConflict
	}
	// 原池实办和应办双方由同一来源重算。临时找不到来源时只进入受阻。
	if t.originalSalaryWinner(a, result.Pool) && workActor(t.team.Members[t.Value.Owner.MemberID]) == t.Value.Owner && t.permit(t.team.Members[t.Value.Owner.MemberID], "entry", "submit", "DRAFT") {
		return true, nil
	}
	return false, t.lostSalarySource(a, result.Pool)
}

// lostSalarySource 只有当时已关闭的胜出行才能用来核对原人的失权事由。
func (t *entryExecution) lostSalarySource(a *ent.HcmTask, pool int64) error {
	for _, r := range t.pool.stored[a.ID] {
		if r.ID == pool && r.Generation == a.Generation && r.BindingID == valueOf(a.AssigneeBindingID) && r.MemberID == valueOf(a.AssigneeMemberID) && r.ClosedAt != nil {
			return t.salaryLoss(a, r)
		}
	}
	return ErrConflict
}

// originalSalaryWinner 在只读副本中按原实办核验，登录的执行人及其授权不变。
func (t *approvalTicket) originalSalaryWinner(a *ent.HcmTask, pool int64) bool {
	actor := t.team.Members[uint32(valueOf(a.AssigneeMemberID))]
	if actor == nil || actor.BindingID != valueOf(a.AssigneeBindingID) {
		return false
	}
	view, row, session := *t, *t.ticket, *t.workSession
	view.ticket, row.workSession, session.me = &row, &session, actor
	return view.recheckWinner(a, pool, "APPROVE")
}

// salaryLoss 委托也要核实双方原绑定，不从当前角色列表推断永久失权。
func (t *entryExecution) salaryLoss(a *ent.HcmTask, r *ent.HcmPerTaskPool) error {
	keys := map[int64]string{r.BindingID: r.ActorKey, t.Value.Owner.BindingID: t.Value.Owner.PersonKey}
	if a.DelegationID != nil {
		d, err := t.Tx.HcmDelegation.Get(t.ctx, *a.DelegationID)
		if err != nil {
			return err
		}
		if d.TenantID != t.row.TenantID || d.BookID != t.row.BookID || d.DelegateBindingID != r.BindingID || r.PrincipalKey == nil || d.PrincipalMemberID != valueOf(a.PrincipalMemberID) {
			return ErrConflict
		}
		keys[d.PrincipalBindingID] = *r.PrincipalKey
	}
	return t.lostSalaryBindings(keys)
}

// lostSalaryBindings 只有权威结束段、版本和证据齐备，才允许后续核实未生效并独立终止。
func (t *entryExecution) lostSalaryBindings(keys map[int64]string) error {
	ids := slices.Sorted(maps.Keys(keys))
	rows, err := t.Tx.HcmPersonBinding.Query().Where(b.IDIn(ids...)).Order(ent.Asc(b.FieldID)).ForShare().All(t.ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(keys) {
		return ErrConflict
	}
	// 受阻证据绑定实际结束段，不用本次请求的理由作依据。
	for _, row := range rows {
		if keys[row.ID] != row.PersonKey {
			return ErrConflict
		}
		if proof := t.bindingEndProof("REBOUND", row); proof != "" {
			t.facts.Permanent, t.facts.Evidence = true, orgDigest(t.row.ID, proof)
			return nil
		}
	}
	return nil
}
