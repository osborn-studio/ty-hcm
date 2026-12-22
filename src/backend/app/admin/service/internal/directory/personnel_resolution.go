// 身份纠错与普通的待遇变动互不授予办理资格。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// CreateResolution 拒绝从此入口办理其他异动。
func (w Workflow) CreateResolution(ctx context.Context, in *api.PersonnelTermRequest) (*api.PersonnelApprovalReceipt, error) {
	if in.GetAxis() != "RESOLUTION" {
		return nil, ErrInvalid
	}
	return w.createPersonnelTerm(ctx, in)
}

// PublishResolutionRule 身份纠错独立核准。
func (w Workflow) PublishResolutionRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return w.publishPersonnel(ctx, in, "resolution")
}

// routeAliases 合并前按新别名回避，拆分批准前仍按已生效归属回避。
func (t *approvalTicket) routeAliases() (map[string]string, error) {
	p := t.body.Term
	if p == nil || p.Resolution == nil || p.Value != "MERGE" {
		return t.aliases, nil
	}
	a := p.Resolution
	if t.aliases[a.FromKey] == a.ToKey && a.ToKey != "" {
		return t.aliases, nil
	}
	return perstore.ResolutionAliases(t.aliases, a.FromKey, a.ToKey, p.Value)
}
