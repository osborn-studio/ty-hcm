package directory

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/flowroute"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// sources 同批读已批准委托，不允许客户端指定代理或延长期限。
func (x *workSession) sources() error {
	if x.me == nil || x.history.root == 0 {
		return nil
	}
	if err := x.loadFiles(); err != nil {
		return err
	}
	a := x.Actor
	// 只读本企业、本账套且当前时刻仍有效的委托。
	rows, err := x.Tx.HcmDelegation.Query().Where(grantbasis.Allowed(grantbasis.Delegation, x.Now), hcmdelegation.TenantID(int64(a.TenantID)), hcmdelegation.BookID(a.BookID),
		hcmdelegation.ValidFromLTE(x.Now), hcmdelegation.ValidUntilGT(x.Now), hcmdelegation.Or(hcmdelegation.RevokedAtIsNil(), hcmdelegation.RevokedAtGT(x.Now))).All(x.ctx)
	if err != nil {
		return err
	}
	x.delegationIDs = map[string]int64{}
	for _, r := range rows {
		if err = x.delegate(r); err != nil {
			return err
		}
	}
	return nil
}

// delegate 原委托绑定已失效时不能落在同账号的新身份上。
func (x *workSession) delegate(r *ent.HcmDelegation) error {
	if !orgText(r.ApprovedRef) || !orgText(r.SourceKey) || !orgText(r.SourceVersion) {
		return ErrConflict
	}
	p := workActor(x.team.Members[uint32(r.PrincipalMemberID)])
	if p.BindingID != r.PrincipalBindingID {
		return nil
	}
	a := workActor(x.team.Members[uint32(r.DelegateMemberID)])
	if a.BindingID != r.DelegateBindingID {
		a = flow.Actor{}
	}
	// 只认已在本账套核准的委托范围。
	d := flow.Delegation{TenantID: x.Actor.TenantID, BookID: x.Actor.BookID, BusinessCode: r.BusinessCode, NodeCode: r.NodeCode,
		Start: r.ValidFrom, End: r.ValidUntil, Principal: p, Delegate: a, Approved: true}
	if json.Unmarshal(r.ScopeSpec, &d.Scope) != nil || len(d.Scope) == 0 {
		return ErrConflict
	}
	x.trackDelegation(r, d)
	return nil
}

// trackDelegation 保留审批委托编号及人事委托版本，防止原号回查换用当前新授权。
func (x *workSession) trackDelegation(r *ent.HcmDelegation, d flow.Delegation) {
	x.delegates = append(x.delegates, d)
	x.delegationIDs[orgDigest(d)] = r.ID
	if r.BusinessCode == "PER" {
		if x.delegationVersions == nil {
			x.delegationVersions = map[int64]int64{}
		}
		x.delegationVersions[r.ID] = r.Version
	}
}

// rule 草稿取当前唯一规则，已提交取冻结版本，即便规则窗口后来到期。
func (t *ticket) rule() *workRule {
	var match *workRule
	for _, r := range t.rules {
		if r.row.RuleKey != workKey(t.Form.Business, t.Scope) || r.rule.BusinessCode != t.Form.Business || r.rule.Scope[0] != t.Form.ObjectId {
			continue
		}
		// 原单已冻结时只认对应版本，不能因后续换版重新选规则。
		if id := t.Value.Frozen.RuleID; id > 0 {
			if r.row.ID == id {
				return r
			}
			continue
		}
		if t.Now.Before(r.rule.Start) || !t.Now.Before(r.rule.End) || r.row.RevokedAt != nil && !t.Now.Before(*r.row.RevokedAt) {
			continue
		}
		// 草稿命中多个有效窗口时拒绝选取，不能依赖查询次序。
		if match != nil {
			return nil
		}
		match = r
	}
	return match
}

// stepAction 当前步骤的完整操作资格。
func (t *ticket) stepAction() string {
	if r, s := t.rule(), t.Value.Step; r != nil && s > 0 && int(s) <= len(r.rule.Nodes) {
		return r.rule.Nodes[s-1].Action
	}
	return ""
}

// route 每次重新解析当前候选资格，不沿用预览、旧委托或旧任职。
func (t *ticket) route(step int32) flow.Resolution {
	r := t.rule()
	if step < 1 || r == nil || int(step) > len(r.rule.Nodes) {
		return flow.Resolution{}
	}
	node := r.rule.Nodes[step-1]
	base := flow.Resolution{TenantID: t.Actor.TenantID, BookID: t.Actor.BookID, BusinessCode: t.Form.Business, ScopeKey: t.Form.ObjectId,
		NodeCode: node.Code, At: t.Now, OwnerKey: t.Value.Owner.PersonKey, SubmitterKey: t.Value.Owner.PersonKey}
	in := flowroute.Input{Base: base, Node: node, Delegations: t.delegates}
	// 仅直属主管指派读取实际组织关系，不用当前登录人代替。
	if node.Mode == "MANAGER" {
		in.Managers = t.managers()
	}
	for _, m := range t.team.Members {
		in.Members = append(in.Members, flowroute.Member{Actor: workActor(m), RoleIDs: m.Roles, Allowed: t.allow(m, node.Action)})
	}
	out, err := flowroute.Build(in)
	if err != nil {
		return base
	}
	return out
}

// selected 解析唯一当前实办人，并核对应办人与委托依据。
func (t *ticket) selected(step int32) (flow.Candidate, error) {
	r := t.route(step)
	a, err := flow.Resolve(r)
	if err != nil {
		return flow.Candidate{}, err
	}
	// 同时核对应办人与代理来源，防止换绑后沿用旧指派。
	for _, c := range r.Candidates {
		if c.Assignee != a {
			continue
		}
		r.Candidates = []flow.Candidate{c}
		if _, err = flow.Resolve(r); err == nil {
			return c, nil
		}
	}
	return flow.Candidate{}, flow.ErrForbidden
}

// live 审批任务必须与当下解析出的完整人员关系完全一致。
func (t *ticket) live() bool {
	if t.Value.State != "PENDING" || len(t.tasks) == 0 {
		return false
	}
	task := t.tasks[len(t.tasks)-1]
	c, err := t.selected(t.Value.Step)
	return err == nil && task.State == "OPEN" && task.Generation == t.Value.Generation && task.StepNo == t.Value.Step && c.Assignee == t.Value.Assignee &&
		task.PrincipalMemberID != nil && *task.PrincipalMemberID == int64(c.Principal.MemberID) && valueOf(task.DelegationID) == t.delegationID(c)
}

// delegationID 保留已核销委托的稳定证据编号。
func (t *ticket) delegationID(c flow.Candidate) int64 {
	if c.Delegation == nil {
		return 0
	}
	return t.delegationIDs[orgDigest(*c.Delegation)]
}

// valueOf 空值转换为查询输出的零值。
func valueOf[T any](p *T) T {
	if p != nil {
		return *p
	}
	var zero T
	return zero
}
