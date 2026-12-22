package directory

import (
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/app/admin/service/internal/flow"
	"time"
)

// workRule 同时保留展示值和固定路由。
type workRule struct {
	row  *ent.HcmFlowRule // 版本原件
	rule flow.Rule        // 固定发布规则
}

// loadRules 一次读取当前账套的规则，新提交按时段解析，存量审批按冻结版本回查。
func (x *workSession) loadRules() error {
	a := x.Actor
	rows, err := x.Tx.HcmFlowRule.Query().Where(hcmflowrule.TenantID(int64(a.TenantID)), hcmflowrule.BookID(a.BookID), hcmflowrule.FormKey("org")).
		Order(ent.Desc(hcmflowrule.FieldID)).All(x.ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		rule := flow.Rule{TenantID: a.TenantID, BookID: a.BookID, CompanyKey: r.CompanyKey, BusinessCode: r.BusinessCode, FormKey: r.FormKey, Start: r.ValidFrom, End: r.ValidUntil}
		if json.Unmarshal(r.ScopeSpec, &rule.Scope) != nil || len(rule.Scope) != 1 || json.Unmarshal(r.Nodes, &rule.Nodes) != nil || flow.CheckRule(rule, nil) != nil {
			return ErrConflict
		}
		x.rules = append(x.rules, &workRule{row: r, rule: rule})
	}
	return nil
}

// makeNodes 只开放单级批准或复核后批准，不允许自定义脚本。
func (x *workSession) makeNodes(in []*api.FlowTarget) ([]flow.Node, error) {
	if len(in) < 1 || len(in) > 2 {
		return nil, ErrInvalid
	}
	var out []flow.Node
	for i, t := range in {
		if t == nil || !x.validTarget(t) {
			return nil, ErrInvalid
		}
		action := "approve"
		if i < len(in)-1 {
			action = "review"
		}
		out = append(out, flow.Node{Code: action, Mode: t.Mode, RoleID: t.RoleId, PersonKey: t.PersonKey, Action: action})
	}
	return out, nil
}

// validTarget 主管按申请时的组织关系实时取得，人员和角色只能选当前企业。
func (x *workSession) validTarget(t *api.FlowTarget) bool {
	switch t.Mode {
	case "ROLE":
		return t.PersonKey == "" && t.RoleId > 0 && x.team.Roles[int64(t.RoleId)] != ""
	case "MANAGER":
		return t.PersonKey == "" && t.RoleId == 0
	case "PERSON":
		for _, m := range x.team.Members {
			if t.PersonKey != "" && m.Person == t.PersonKey && t.RoleId == 0 {
				return true
			}
		}
	}
	return false
}

// view 不读取人员私密字段，时间按左闭右开时刻保存。
func (r *workRule) view() *api.FixedRule {
	q := r.rule
	item := &api.FixedRule{Id: r.row.ID, Business: q.BusinessCode, ObjectId: q.Scope[0], Revision: r.row.RevisionNo,
		From: q.Start.UTC().Format(time.RFC3339), Until: q.End.UTC().Format(time.RFC3339), Name: fmt.Sprintf("%s · %s", q.BusinessCode, q.Scope[0])}
	for _, n := range q.Nodes {
		item.Nodes = append(item.Nodes, &api.FlowTarget{Mode: n.Mode, PersonKey: n.PersonKey, RoleId: n.RoleID})
	}
	return item
}
