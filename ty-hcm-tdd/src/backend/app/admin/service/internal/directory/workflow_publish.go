package directory

import (
	"context"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
	"time"
)

// SaveRule 规则只新增版本，旧单始终读取冻结版本。
func (w Workflow) SaveRule(ctx context.Context, in *api.RuleChange) (*api.FixedRule, error) {
	var out *api.FixedRule
	err := w.run(ctx, true, true, func(x *workSession) error {
		var err error
		out, err = x.publishRule(in)
		return err
	})
	return out, err
}

// publishRule 先核对重复请求，再校验本次配置版本。
func (x *workSession) publishRule(in *api.RuleChange) (*api.FixedRule, error) {
	r := in.GetRule()
	if r == nil || r.Id != 0 || r.Revision != 0 || !orgText(in.Reason) || x.choice(r.Business, r.ObjectId) == nil {
		return nil, ErrInvalid
	}
	q := x.request("RULE", in.RequestKey, "org:"+r.Business+":"+r.ObjectId, in)
	c, err := x.prior(q)
	if err != nil {
		return nil, err
	}
	if c != nil {
		for _, old := range x.rules {
			if ruleRef(old.row.ID) == c.ResultRef {
				return old.view(), nil
			}
		}
		return nil, ErrConflict
	}
	return x.releaseRule(in, q)
}

// parseRule 依据真实组织编号核对重叠范围。
func (x *workSession) parseRule(r *api.FixedRule) (flow.Rule, error) {
	a := x.Actor
	rule := flow.Rule{TenantID: a.TenantID, BookID: a.BookID, CompanyKey: fmt.Sprint(x.history.root), BusinessCode: r.Business, FormKey: "org", Scope: []string{r.ObjectId}}
	var err error
	if rule.Nodes, err = x.makeNodes(r.Nodes); err != nil {
		return rule, err
	}
	rule.Start, err = time.Parse(time.RFC3339, r.From)
	if err != nil || rule.Start.Nanosecond() != 0 {
		return rule, ErrInvalid
	}
	rule.End, err = time.Parse(time.RFC3339, r.Until)
	if err != nil || rule.End.Nanosecond() != 0 || !rule.End.After(x.Now) {
		return rule, ErrInvalid
	}
	return rule, x.checkWindows(rule, r)
}

// insertRule 生成不可覆盖的发布编号。
func (x *workSession) insertRule(r flow.Rule) (*workRule, error) {
	key := workKey(r.BusinessCode, x.choice(r.BusinessCode, r.Scope[0]).OrgId)
	rev := int32(1)
	for _, old := range x.rules {
		if old.row.RuleKey == key && old.row.RevisionNo >= rev {
			rev = old.row.RevisionNo + 1
		}
	}
	nodes, err := json.Marshal(r.Nodes)
	if err != nil {
		return nil, err
	}
	scope, err := json.Marshal(r.Scope)
	if err != nil {
		return nil, err
	}
	row, err := x.Tx.HcmFlowRule.Create().SetTenantID(int64(r.TenantID)).SetBookID(r.BookID).SetRuleKey(key).SetRevisionNo(rev).
		SetCompanyKey(r.CompanyKey).SetBusinessCode(r.BusinessCode).SetFormKey(r.FormKey).SetScopeSpec(scope).SetNodes(nodes).SetValidFrom(r.Start).
		SetValidUntil(r.End).SetPublishedAt(x.Now).SetPublishedBy(int64(x.Actor.UserID)).Save(x.ctx)
	return &workRule{row: row, rule: r}, err
}

// auditRule 使使用旧配置的预览立即过期。
func (x *workSession) auditRule(saved *workRule, q flow.Request, reason string) (*api.FixedRule, error) {
	if err := x.Tx.HcmTenantGuard.UpdateOneID(int64(x.Actor.TenantID)).AddVersion(1).Exec(x.ctx); err != nil {
		return nil, err
	}
	ref := ruleRef(saved.row.ID)
	c, err := x.record(q, ref, "COMPLETED")
	if err != nil {
		return nil, err
	}
	_, err = x.log(c, ref, workLog{Before: x.Guard, After: x.Guard + 1, ReasonDigest: orgDigest(reason)})
	return saved.view(), err
}

// releaseRule 发布时确认企业版本仍有效。
func (x *workSession) releaseRule(in *api.RuleChange, q flow.Request) (*api.FixedRule, error) {
	r := in.Rule
	if in.Guard != x.Guard {
		return nil, ErrConflict
	}
	rule, err := x.parseRule(r)
	if err != nil {
		return nil, err
	}
	saved, err := x.insertRule(rule)
	if err != nil {
		return nil, err
	}
	return x.auditRule(saved, q, in.Reason)
}

// checkWindows 同编号不同目录别名也不能重复生效。
func (x *workSession) checkWindows(rule flow.Rule, r *api.FixedRule) error {
	var values []flow.Rule
	for _, old := range x.rules {
		other := old.rule
		if old.row.RuleKey == workKey(r.Business, x.choice(r.Business, r.ObjectId).OrgId) {
			other.Scope = rule.Scope
		}
		values = append(values, other)
	}
	return flow.CheckRule(rule, values)
}
