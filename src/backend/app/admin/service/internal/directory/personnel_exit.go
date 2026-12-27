// 离职按生效首日截止一份雇佣，其他雇佣继续在册。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PublishExitRule 仅发布离职审批。
func (w Workflow) PublishExitRule(ctx context.Context, in *api.PersonnelRuleRequest) (*api.FixedRule, error) {
	return w.publishPersonnel(ctx, in, "exit")
}

// CreateExit 最后工作日仍有效，按自然日取次日。
func (w Workflow) CreateExit(ctx context.Context, in *api.PersonnelExitRequest) (*api.PersonnelApprovalReceipt, error) {
	span, err := per.BusinessPeriod(in.GetLastDay(), in.GetLastDay())
	if err != nil {
		return nil, ErrInvalid
	}
	q := &api.PersonnelTermRequest{ObjectId: in.ObjectId, SourceKey: in.SourceKey, SourceVersion: in.SourceVersion, RequestId: in.RequestId, Axis: "EXIT", EffectiveOn: span.Until}
	return w.createPersonnelTerm(ctx, q)
}

// reviewExit 持锁核准尚在任的主职和来源工号，避免制造空期间。
func (v *termChange) reviewExit() error {
	if !v.job.ValidFrom.Before(v.q.Day) || !v.segment.ValidFrom.Before(v.q.Day) {
		return roles.ErrConflict
	}
	x := &transferChange{termChange: v}
	v.leaving = x
	if err := v.reviewExitSegments(); err != nil {
		return err
	}
	// 未生效预约先处理，已生效的目标属性再核实。
	if err := x.exitFacts(); err != nil {
		return err
	}
	return v.loadSources()
}

// exitInstruction 与原申请的清单顺序一一对应，重放不另编号。
func (t *approvalTicket) exitInstruction(n int64) string {
	if t.body.ExitItemsFrom != 0 {
		return fmt.Sprintf("PER-EXIT-%d-%d", t.body.ExitItemsFrom, n)
	}
	return fmt.Sprintf("%s-%d", t.revisionRef(), n)
}

// showExit 显示核准的责任、原项目和回执。未接通项始终显示未结。
func (t *approvalTicket) showExit(out *api.PersonnelApprovalReceipt) {
	out.AssignmentLast = t.body.Term.Last
	for i, item := range t.body.Term.Items {
		row := &api.PersonnelExitItem{Kind: item.Kind, SourceItem: item.Item, PeriodKey: item.Period, Owner: item.Owner, State: item.State, Proof: item.Proof, Receipt: item.Receipt}
		// 未实际生效的交接不产生指令。
		if item.State != "NOT_APPLICABLE" && t.execution != nil && t.execution.State == "APPLIED" {
			row.Instruction = t.exitInstruction(int64(i + 1))
			if item.Prior > 0 {
				row.PriorInstruction = t.exitInstruction(item.Prior)
			}
		}
		out.ExitItems = append(out.ExitItems, row)
	}
}
