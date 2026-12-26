// 规则查询沿用原企业配置资格。新状态按当前账套筛选，只返回分类、有效期和签认状态。
package directory

import (
	"encoding/json"
	"slices"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
)

// policyReviews 企业全键的版本一次读取。固定审批版与同键、同修订的核准依据合并展示。
func (x *workSession) policyReviews(out *api.WorkRules, rules []*workRule) error {
	rows, err := x.Tx.HcmPerPolicy.Query().Where(p.TenantID(int64(x.Actor.TenantID)), p.StateNEQ("LEGACY")).
		Order(ent.Desc(p.FieldID)).All(x.ctx)
	if err != nil {
		return err
	}
	return x.reviewRows(out, rules, rows)
}

// reviewRows 新政策核对状态和已签发流程分别按原版标记。
func (x *workSession) reviewRows(out *api.WorkRules, rules []*workRule, rows []*ent.HcmPerPolicy) error {
	confirmed := map[policyApproval]*api.PersonnelRuleReview{}
	for _, row := range rows {
		v, err := x.policySummary(row)
		if err != nil {
			return err
		}
		if v == nil {
			continue
		}
		// 旧表单即使与新待核版同名，也保留独立的历史事实。
		if v.State == "CONFIRMED" && v.Kind == "APPROVAL" && v.Subtype == "APPROVAL" {
			confirmed[policyApproval{row.PolicyKey, row.RevisionNo}] = v
		}
		out.Reviews = append(out.Reviews, v)
	}
	return appendFixedReviews(out, rules, confirmed)
}

// policyApproval 对应固定表单的稳定键和签发修订，不能仅按门店猜测。
type policyApproval struct {
	key      string // 原规则号
	revision int64  // 签发修订
}

// policySummary 原始文件中不返回签认依据、身份、薪资字段及人员键。
func (x *workSession) policySummary(row *ent.HcmPerPolicy) (*api.PersonnelRuleReview, error) {
	var area struct {
		Books   []int64 `json:"bookScope"` // 作用账套
		Subtype string  `json:"subtype"`   // 白名单子类
		Form    string  `json:"formKey"`   // 审批表单
	}
	if json.Unmarshal(row.Spec, &area) != nil {
		return nil, ErrConflict
	}
	if !slices.Contains(area.Books, x.Actor.BookID) {
		return nil, nil
	}
	// 版本日期按原业务日表示。
	v := &api.PersonnelRuleReview{PolicyId: row.ID, Kind: row.Kind, State: row.State, Subtype: area.Subtype, FormKey: area.Form,
		Revision: row.RevisionNo, From: row.ValidFrom.Format(time.DateOnly)}
	if row.ValidUntil != nil {
		v.Until = row.ValidUntil.Format(time.DateOnly)
	}
	return v, nil
}

// appendFixedReviews 保留既有发布接口的原号，已受理的历史引用不改挂。
func appendFixedReviews(out *api.WorkRules, rules []*workRule, confirmed map[policyApproval]*api.PersonnelRuleReview) error {
	for _, r := range rules {
		q := r.view()
		out.Rules = append(out.Rules, q)
		v := confirmed[policyApproval{r.row.RuleKey, int64(q.Revision)}]
		if v == nil {
			v = &api.PersonnelRuleReview{Kind: "APPROVAL", Subtype: "APPROVAL", State: "LEGACY", FormKey: r.rule.FormKey,
				Revision: int64(q.Revision), From: q.From, Until: q.Until}
			out.Reviews = append(out.Reviews, v)
		}
		// 原件重复映射、表单不一致都不能展示为已核。
		if v.RuleId != 0 || v.FormKey != r.rule.FormKey {
			return ErrConflict
		}
		v.RuleId = q.Id
	}
	return nil
}
