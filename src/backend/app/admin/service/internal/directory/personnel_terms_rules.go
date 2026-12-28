// 异动与入职分别发布和回查固定审批规则。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
)

// personnelRuleKey 旧入职键保持不变，异动有自己的版本与窗口。
func personnelRuleKey(form, company, store string) string {
	prefix := map[string]string{"history": "PER-HISTORY-", "profile": "PER-PROFILE-", "resolution": "PER-RES-", "exit": "PER-EXIT-", "entry": "PER-", "secondment": "PER-AUX-", "transfer": "PER-MOVE-"}[form]
	if prefix == "" {
		prefix = "PER-TERM-"
	}
	return prefix + orgDigest(company, store)[:48]
}

// PublishTermRule 只允许当前企业受权管理人配置新的异动规则。
func (w Workflow) PublishTermRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return w.publishPersonnel(ctx, in, "term")
}
