// 支援与兼职只按企业批准的来源办理，账户调店不能代替本次核验。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
)

// PublishSecondmentRule 接收和派出授权由同一固定表单独立复核。
func (w Workflow) PublishSecondmentRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return w.publishPersonnel(ctx, in, "secondment")
}

// CreateSecondment 只可按待核来源标注的任职类型受理。
func (w Workflow) CreateSecondment(ctx context.Context, in *api.PersonnelTermRequest) (*api.PersonnelApprovalReceipt, error) {
	if !additionalAssignment(in.GetAxis()) {
		return nil, ErrInvalid
	}
	return w.createPersonnelTerm(ctx, in)
}

// additionalAssignment 不以额外任职替代主职。
func additionalAssignment(axis string) bool { return axis == "SECONDMENT" || axis == "PART_TIME" }
