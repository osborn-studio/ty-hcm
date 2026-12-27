// 经办和终审的实际人及委托授权分开保存，送审后按原绑定重核。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
	"maps"
	"slices"
)

// approvalKey 原受理修订决定办理方向，申请人不能替换前件。
func (z *recordCheck) approvalKey() per.ApprovalKey {
	return per.ApprovalKey{Tenant: z.q.Tenant, Book: z.q.Book, Revision: z.row.ID, Kind: z.proof.Value}
}

// parties 实办、原提交和终审分别从本次待办和冻结证据取回。
func (z *recordCheck) parties() error {
	k := &z.check
	k.Step = z.row.ApprovalState
	k.Aliases, k.Handlers = z.aliases, slices.Collect(maps.Keys(z.owners.people))
	a := ProfileArchive{Ctx: z.ctx, Tx: z.Tx}
	k.Submission, k.Archive = a, a
	if k.Step == "PENDING" {
		k.Step = "APPROVING"
	}
	// 两次授权查询都以当前事务中的记录为准。
	if err := z.originalMakerGrant(a); err != nil {
		return err
	}
	if k.Step != "DRAFT" {
		if err := z.approver(a); err != nil {
			return err
		}
	}
	if err := z.fieldGrant(); err != nil {
		return err
	}
	return z.bindingVersions()
}

// originalMakerGrant 只有首次送审能用当前经办，审批之后均查回原绑定。
func (z *recordCheck) originalMakerGrant(a ProfileArchive) error {
	k := &z.check
	maker := z.me.MembershipID
	if k.Step != "DRAFT" {
		s, err := a.ReadSubmission(z.approvalKey())
		if err != nil {
			return err
		}
		maker = uint32(s.Grant.Member)
	}
	var err error
	k.Maker, err = z.pairGrant(maker, k.Kind)
	return err
}

// approver 审批中只认当前选中来源；批准后不能用下一位候选人补位。
func (z *recordCheck) approver(a ProfileArchive) error {
	k := &z.check
	if k.Step == "APPROVED" {
		s, err := a.ReadApproved(z.approvalKey())
		if err != nil {
			return err
		}
		d := s.Grant.Delegation
		return z.assignApproval(uint32(s.Grant.Member), uint32(d.Member), d.ID)
	}
	if z.pool == nil || z.pool.chosen == nil {
		return ErrForbidden
	}
	// 直接办理和委托办理必须区分。
	c := z.pool.chosen.Candidate
	if c.Delegation != nil {
		return z.assignApproval(z.me.MembershipID, c.Principal.MemberID, z.delegationID(c))
	}
	return z.assignApproval(z.me.MembershipID, 0, 0)
}

// assignApproval 先核实实际人全部范围，委托人另外单独复验。
func (z *recordCheck) assignApproval(member, principal uint32, deleg int64) error {
	k := &z.check
	var err error
	k.Approver, err = z.pairGrant(member, "APPROVE_"+k.Kind)
	if err != nil || principal == 0 && deleg == 0 {
		return err
	}
	return z.delegateGrant(principal, deleg)
}

// delegateGrant 委托本身和双方实际权限都必须延续至当前命令。
func (z *recordCheck) delegateGrant(member uint32, id int64) error {
	g := &z.check.Approver
	p, err := z.pairGrant(member, g.Action)
	if err != nil {
		return err
	}
	for _, d := range z.delegates {
		if z.delegationIDs[orgDigest(d)] != id || d.Principal.BindingID != p.Binding || d.Delegate.BindingID != g.Binding {
			continue
		}
		// 代次以外，委托范围和生效时间也须覆盖双方全部门店。
		if id <= 0 || z.Now.Before(d.Start) || !z.Now.Before(d.End) || !d.Approved || !z.pairDelegation(d.Scope) {
			return ErrForbidden
		}
		g.Principal, g.PrincipalWorks = p.Actor, p.Works
		g.Delegation = per.ProfileDelegation{ID: id, Member: p.Member, Binding: p.Binding, Authority: orgDigest(p.Authority, z.delegationVersions[id])}
		return nil
	}
	return ErrForbidden
}

// pairDelegation 一张表单经办店的委托不能代替其他店。
func (z *recordCheck) pairDelegation(scope []string) bool {
	for _, w := range z.body.Pair.Scope {
		if !slices.Contains(scope, w.Store) {
			return false
		}
	}
	return true
}

// bindingVersions 对照三方各自仍有效的绑定代次，不使用随无关命令变化的企业版本。
func (z *recordCheck) bindingVersions() error {
	m, a := &z.check.Maker, &z.check.Approver
	ids := []int64{m.Binding, a.Binding, a.Delegation.Binding}
	rows, err := z.Tx.HcmPersonBinding.Query().Where(b.IDIn(ids...), b.EndedAtIsNil()).Select(b.FieldID, b.FieldVersion, b.FieldPersonKey).All(viewer.NewSystemViewerContext(z.ctx))
	if err != nil {
		return err
	}
	byID := map[int64]*ent.HcmPersonBinding{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	// 无效原绑定不得以新代次接管。
	m.Epoch = pairEpoch(byID[m.Binding], m.Actor)
	a.Epoch = pairEpoch(byID[a.Binding], a.Actor)
	a.Delegation.Epoch = pairEpoch(byID[a.Delegation.Binding], a.Principal)
	if !m.SameAuthority(*m) || z.check.Step != "DRAFT" && !a.SameAuthority(*a) {
		return ErrForbidden
	}
	return nil
}

// pairEpoch 绑定为空、已关闭或不是该自然人时不签发代次。
func pairEpoch(b *ent.HcmPersonBinding, person string) int64 {
	if b == nil || b.PersonKey != person {
		return 0
	}
	return b.Version
}
