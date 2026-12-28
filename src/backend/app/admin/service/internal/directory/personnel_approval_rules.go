// 人事审批沿用平台企业锁、管理资格和固定规则，各表单分别核对版本。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"time"
	// 复用已有流程规则和受控来源。
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// PersonnelRules 仅核准企业配置人员可读规则。
func (w Workflow) PersonnelRules(ctx context.Context, _ *api.Empty) (*api.WorkRules, error) {
	out := &api.WorkRules{}
	err := w.run(ctx, true, false, func(x *workSession) error {
		rules, err := x.approvalRules()
		if err != nil {
			return err
		}
		// 同一账套按实际发布原号回查所有表单，历史签发不能推定为双人核准。
		out.Guard = x.Guard
		return x.policyReviews(out, rules)
	})
	if err != nil {
		return nil, err
	}
	return out, err
}

// approvalRules 规则列表不混入原组织单。当前和旧版本按行标识区分。
func (x *workSession) approvalRules() ([]*workRule, error) {
	a := x.Actor
	rows, err := x.Tx.HcmFlowRule.Query().Where(hcmflowrule.TenantID(int64(a.TenantID)), hcmflowrule.BookID(a.BookID),
		hcmflowrule.BusinessCode("PER"), hcmflowrule.FormKeyIn("entry", "term", "transfer", "secondment", "exit", "resolution", "history", "profile")).Order(ent.Desc(hcmflowrule.FieldID)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	var list []*workRule
	// 不忽略缺损的已发布版本。
	for _, row := range rows {
		r := flow.Rule{TenantID: a.TenantID, BookID: a.BookID, CompanyKey: row.CompanyKey, BusinessCode: "PER", FormKey: row.FormKey, Start: row.ValidFrom, End: row.ValidUntil}
		if json.Unmarshal(row.ScopeSpec, &r.Scope) != nil || len(r.Scope) != 1 || json.Unmarshal(row.Nodes, &r.Nodes) != nil || flow.CheckRule(r, nil) != nil {
			return nil, ErrConflict
		}
		list = append(list, &workRule{row: row, rule: r})
	}
	return list, nil
}

// PublishPersonnelRule 管理资格与审批资格分开验证。
func (w Workflow) PublishPersonnelRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return w.publishPersonnel(ctx, in, "entry")
}

// publishPersonnel 管理授权、事务和发布审计在两种表单保持一致。
func (w Workflow) publishPersonnel(ctx context.Context, in *api.PersonnelRuleRequest, form string) (*api.FixedRule, error) {
	var out *api.FixedRule
	err := w.run(ctx, true, true, func(x *workSession) error {
		var err error
		out, err = x.publishApproval(in, form)
		return err
	})
	return out, err
}

// publishApproval 仅接受人事管理人从授权来源定位的门店。
func (x *workSession) publishApproval(in *api.PersonnelRuleRequest, form string) (*api.FixedRule, error) {
	q, s := in.GetChange(), in.GetSource()
	r := q.GetRule()
	if r == nil || s == nil || r.Business != "PER" || r.ObjectId != s.ObjectId || r.Id != 0 || r.Name != "" || r.Revision != 0 || !orgText(q.Reason) {
		return nil, ErrInvalid
	}
	company, store, err := x.approvalCompany(s)
	if err != nil {
		return nil, err
	}
	// 同一公司和门店只允许一个有效审批窗口。
	rules, err := x.approvalRules()
	if err != nil {
		return nil, err
	}
	action := publicationCode(form)
	req := x.request(action, q.RequestKey, form+":"+orgDigest(company, store)[:40], in)
	return x.releaseApproval(q, req, approvalScope{company: company, form: form}, rules)
}

// approvalCompany 以核准来源反查法人，防止伪造公司或跨店配置。
func (x *workSession) approvalCompany(s *api.PersonnelMatchRequest) (string, string, error) {
	store := x.entryStore(s.ObjectId)
	v, err := per.RecordID(s.SourceVersion)
	if store == "" || !matchKey(s.SourceKey) || s.TraceId != "" || err != nil || fmt.Sprint(v) != s.SourceVersion {
		return "", "", ErrInvalid
	}
	loc, err := time.LoadLocation(x.team.Book.TimeZone)
	if err != nil {
		return "", "", err
	}
	// 规则发布日按业务账套时区计算。
	day, err := time.Parse(time.DateOnly, x.Now.In(loc).Format(time.DateOnly))
	if err != nil {
		return "", "", err
	}
	src := perstore.Lookup{Tenant: int64(x.Actor.TenantID), Book: x.Actor.BookID, Day: day, Store: store, Key: s.SourceKey, Version: v}
	company, _, err := src.DraftSource(x.ctx, x.Tx.Client())
	return company, store, err
}

// entryStore 解析企业核准目录中的人工入职门店。
func (x *workSession) entryStore(id string) string {
	var key string
	for _, it := range personnelItems(x.team.Catalog) {
		if it.Action != "entry" {
			continue
		}
		for _, o := range it.Objects {
			// 门店与范围键必须唯一。
			if o.ID != id || o.Kind != "STORE" || o.Group != "" {
				continue
			}
			if key != "" && key != o.Key {
				return ""
			}
			key = o.Key
		}
	}
	return key
}

// storeObject 由目录中的门店键反查唯一对象编号，服务端不接收页面传入的接收对象。
func (x *workSession) storeObject(store string) string {
	var id string
	for _, it := range personnelItems(x.team.Catalog) {
		if it.Action != "entry" {
			continue
		}
		for _, o := range it.Objects {
			// 只有未分组门店对象能作为接收门店授权对象。
			if o.Kind != "STORE" || o.Group != "" || o.Key != store {
				continue
			}
			if id != "" && id != o.ID {
				return ""
			}
			id = o.ID
		}
	}
	return id
}

// publicationCode 规则回查和发布共用固定表单对应的原受理域。
func publicationCode(form string) string {
	return map[string]string{"history": "PER_HISTORY_RULE", "profile": "PER_PROFILE_RULE", "entry": "PER_RULE", "term": "PER_TERM_RULE", "transfer": "PER_TRANSFER_RULE", "secondment": "PER_AUX_RULE", "exit": "PER_EXIT_RULE", "resolution": "PER_RESOLUTION_RULE"}[form]
}
