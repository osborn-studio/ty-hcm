// 受理时和每次审批前，重新装配同企业的当前身份、委托和人员别名。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/flowroute"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/per"
	"strconv"
)

// approvalAliases 仅使用企业内已核准的合并关系，禁止通过账号别名绕开回避。
func (x *workSession) approvalAliases() (map[string]string, error) {
	rows, err := x.Tx.HcmPerPerson.Query().Where(hcmperperson.TenantID(int64(x.Actor.TenantID))).
		Select(hcmperperson.FieldID, hcmperperson.FieldPersonKey, hcmperperson.FieldCanonicalID, hcmperperson.FieldState).All(x.ctx)
	if err != nil {
		return nil, err
	}
	return approvalAliasMap(rows)
}

// approvalAliasMap 通过稳定编号索引企业内人员。
func approvalAliasMap(rows []*ent.HcmPerPerson) (map[string]string, error) {
	names := map[int64]string{}
	for _, r := range rows {
		names[r.ID] = r.PersonKey
	}
	// 合并链允许多级，缺少目标不可继续。
	out := map[string]string{}
	for _, r := range rows {
		if r.CanonicalID == nil {
			continue
		}
		key := names[*r.CanonicalID]
		if key == "" || r.State != "MERGED" {
			return nil, ErrConflict
		}
		out[r.PersonKey] = key
	}
	return out, nil
}

// approvalDelegates 人事账套没有组织事项时也须按同一委托规则核验代理。
func (x *workSession) approvalDelegates() error {
	if x.delegationIDs != nil {
		return nil
	}
	a := x.Actor
	rows, err := x.Tx.HcmDelegation.Query().Where(grantbasis.Allowed(grantbasis.Delegation, x.Now), hcmdelegation.TenantID(int64(a.TenantID)), hcmdelegation.BookID(a.BookID),
		hcmdelegation.BusinessCode("PER"), hcmdelegation.ValidFromLTE(x.Now), hcmdelegation.ValidUntilGT(x.Now),
		hcmdelegation.Or(hcmdelegation.RevokedAtIsNil(), hcmdelegation.RevokedAtGT(x.Now))).All(x.ctx)
	if err != nil {
		return err
	}
	// delegate 核对双边绑定及受控批准来源。
	x.delegationIDs = map[string]int64{}
	for _, r := range rows {
		if err = x.delegate(r); err != nil {
			return err
		}
	}
	return nil
}

// approvalRoute 只从冻结规则选人，表单不提供候选人或委托人。
func (t *approvalTicket) approvalRoute(step int32) flow.Resolution {
	if t.fixed == nil || step < 1 || int(step) > len(t.fixed.rule.Nodes) {
		return flow.Resolution{}
	}
	n := t.fixed.rule.Nodes[step-1]
	base := flow.Resolution{TenantID: t.Actor.TenantID, BookID: t.Actor.BookID, BusinessCode: "PER", ScopeKey: t.body.Object,
		NodeCode: n.Code, OwnerKey: t.body.Owner, SubmitterKey: t.body.Owner, At: t.Now}
	in := t.nodeRoute(base, n)
	// 每一候选人都使用自己的完整授权。
	for _, m := range t.team.Members {
		in.Members = append(in.Members, flowroute.Member{Actor: workActor(m), RoleIDs: m.Roles, Allowed: t.permit(m, n.Action, n.Code, "PENDING")})
	}
	return t.checkRoute(in)
}

// nodeRoute 接收委托和主管均严格取目标门店，其他动作按原店核验。
func (t *approvalTicket) nodeRoute(base flow.Resolution, n flow.Node) flowroute.Input {
	store := t.body.Store
	if n.Action == "receive" && t.crossStore() {
		base.ScopeKey, store = t.body.Term.Target.Object, t.body.Term.Target.Store
	}
	in := flowroute.Input{Base: base, Node: n, Delegations: t.delegates}
	if n.Mode == "MANAGER" {
		in.Managers = t.storeManagers(store)
	}
	return in
}

// checkRoute 过滤别名冲突和不再有效的授权。
func (t *approvalTicket) checkRoute(in flowroute.Input) flow.Resolution {
	base := in.Base
	r, err := flowroute.Build(in)
	if err != nil {
		return base
	}
	// 核对本次变更拟形成的身份映射。
	aliases, err := t.routeAliases()
	if err != nil {
		return base
	}
	filtered, err := per.IndependentResolution(r, aliases)
	if err != nil {
		return base
	}
	return filtered
}

// approvalManagers 在组织历史中复查门店原始稳定编号，未同步的门店不推断人选。
func (t *approvalTicket) approvalManagers() []string {
	return t.storeManagers(t.body.Store)
}

// storeManagers 接收按目标店取负责人，其他步骤仍按原店取。范围修改不影响其他节点。
func (t *approvalTicket) storeManagers(store string) []string {
	id, err := strconv.ParseUint(store, 10, 32)
	if err != nil || id == 0 || strconv.FormatUint(id, 10) != store || t.history.root == 0 {
		return nil
	}
	local := *t.ticket
	local.Scope = uint32(id)
	return local.managers()
}

// currentCandidate 保留待办实际绑定的委托凭据，不能只比对人员名。
func currentCandidate(r flow.Resolution) (flow.Candidate, error) {
	actor, err := flow.Resolve(r)
	if err != nil {
		return flow.Candidate{}, err
	}
	// 同一实办人也必须精确匹配委托原件。
	for _, c := range r.Candidates {
		if actor != c.Assignee {
			continue
		}
		r.Candidates = []flow.Candidate{c}
		if _, err = flow.Resolve(r); err == nil {
			return c, nil
		}
	}
	return flow.Candidate{}, flow.ErrForbidden
}
