// 规则版本只允许追加，已受理修订始终回查同一冻结行。
package directory

import (
	"encoding/json"
	"math"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
)

// approvalScope 发布表单由服务入口确定，不通过命令名或客户端推断。
type approvalScope struct {
	company string // 已核准法人
	form    string // 服务端固定表单
}

// releaseApproval 同请求重复发布时仍须校验管理资格和来源作用域。
func (x *workSession) releaseApproval(q *api.RuleChange, req flow.Request, scope approvalScope, rules []*workRule) (*api.FixedRule, error) {
	cmd, err := x.prior(req)
	if err != nil {
		return nil, err
	}
	if cmd != nil {
		return approvalRuleView(rules, cmd.ResultRef)
	}
	// 新配置必须使用当前企业版本。
	if q.Guard != x.Guard {
		return nil, ErrConflict
	}
	return x.publishWindow(q, req, scope, rules)
}

// approvalRuleView 同号重放只回读原发布版本。
func approvalRuleView(rules []*workRule, ref string) (*api.FixedRule, error) {
	for _, old := range rules {
		if ruleRef(old.row.ID) == ref {
			return old.view(), nil
		}
	}
	return nil, ErrConflict
}

// publishWindow 完成规则和发布记录的单次提交。
func (x *workSession) publishWindow(q *api.RuleChange, req flow.Request, scope approvalScope, rules []*workRule) (*api.FixedRule, error) {
	r, err := x.makeApprovalRule(q.Rule, scope)
	if err != nil {
		return nil, err
	}
	// 同一表单才检查窗口重叠。
	saved, err := x.insertApprovalRule(r, rules)
	if err != nil {
		return nil, err
	}
	return x.auditRule(saved, req, q.Reason)
}

// makeApprovalRule 节点只采用平台的指定人、角色或直属主管。
func (x *workSession) makeApprovalRule(q *api.FixedRule, scope approvalScope) (flow.Rule, error) {
	a := x.Actor
	r := flow.Rule{TenantID: a.TenantID, BookID: a.BookID, CompanyKey: scope.company, BusinessCode: "PER", FormKey: scope.form, Scope: []string{q.ObjectId}}
	var err error
	r.Nodes, err = x.personnelNodes(scope.form, q.Nodes)
	if err != nil {
		return r, err
	}
	// 半开区间使用整秒，避免数据库精度变化。
	r.Start, err = time.Parse(time.RFC3339, q.From)
	if err != nil || r.Start.Nanosecond() != 0 {
		return r, ErrInvalid
	}
	r.End, err = time.Parse(time.RFC3339, q.Until)
	if err != nil || r.End.Nanosecond() != 0 || !r.End.After(x.Now) {
		return r, ErrInvalid
	}
	return r, nil
}

// personnelNodes 旧协议只提供指派对象，步骤的业务含义由正式发布规则统一确定。
func (x *workSession) personnelNodes(form string, in []*api.FlowTarget) ([]flow.Node, error) {
	actions, err := flow.PersonnelActions(form, len(in))
	if err != nil {
		return nil, ErrInvalid
	}
	nodes := make([]flow.Node, len(in))
	for i, target := range in {
		if target == nil || !x.validTarget(target) {
			return nil, ErrInvalid
		}
		nodes[i] = flow.Node{Code: actions[i], Action: actions[i], Mode: target.Mode, RoleID: target.RoleId, PersonKey: target.PersonKey}
	}
	return nodes, nil
}

// insertApprovalRule 用实际门店键归并别名，不允许相同法人同店同时间发布两次。
func (x *workSession) insertApprovalRule(r flow.Rule, rules []*workRule) (*workRule, error) {
	key := personnelRuleKey(r.FormKey, r.CompanyKey, x.entryStore(r.Scope[0]))
	existing, rev := []flow.Rule{}, int32(1)
	for _, old := range rules {
		if old.row.RuleKey != key {
			continue
		}
		// 同范围版本只能单调递增。
		if old.row.RevisionNo == math.MaxInt32 {
			return nil, ErrConflict
		}
		rev = max(rev, old.row.RevisionNo+1)
		other := old.rule
		other.Scope = r.Scope
		existing = append(existing, other)
	}
	// 发布与审计共用同一企业事务。
	if err := flow.CheckRule(r, existing); err != nil {
		return nil, err
	}
	return x.persistApprovalRule(r, key, rev)
}

// persistApprovalRule 同时持久化固定事项、门店、步骤和实际发布者。
func (x *workSession) persistApprovalRule(r flow.Rule, key string, rev int32) (*workRule, error) {
	scope, err := json.Marshal(r.Scope)
	if err != nil {
		return nil, err
	}
	nodes, err := json.Marshal(r.Nodes)
	if err != nil {
		return nil, err
	}
	// 已发布规则不可原地换人。
	row, err := x.Tx.HcmFlowRule.Create().SetTenantID(int64(r.TenantID)).SetBookID(r.BookID).SetRuleKey(key).SetRevisionNo(rev).
		SetCompanyKey(r.CompanyKey).SetBusinessCode(r.BusinessCode).SetFormKey(r.FormKey).SetScopeSpec(scope).SetNodes(nodes).SetValidFrom(r.Start).
		SetValidUntil(r.End).SetPublishedAt(x.Now).SetPublishedBy(int64(x.Actor.UserID)).Save(x.ctx)
	return &workRule{row: row, rule: r}, err
}
