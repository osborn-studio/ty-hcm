// 冲突预览只展示可访问的原单，不暴露隐藏冲突的门店或数量。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/perstore"
	"slices"
)

// moveConflicts 只返回本人确实有原单查看权的关联申请编号。
func (c *comparison) moveConflicts() error {
	docs, err := perstore.MoveConflicts(c.ctx, c.Tx, c.doc, c.row)
	if err != nil || len(docs) == 0 {
		return err
	}
	items, err := c.pageCases(docs)
	if err != nil {
		return err
	}
	// 冲突可能来自不同门店，不沿用当前异动的经办资格。
	for _, t := range items {
		if t.owners != nil && t.matchesDocket(t.owners.docket) && t.permit(t.me, "entry", "submit", "DRAFT") {
			c.addConflict(t)
		}
	}
	slices.Sort(c.detail.Conflicts)
	return nil
}

// addConflict 保留可回查单号，摘要限于当前可见事项和进度。
func (c *comparison) addConflict(t *approvalTicket) {
	id := fmt.Sprint(t.row.CaseID)
	c.detail.Conflicts = append(c.detail.Conflicts, id)
	if c.detail.Checks == nil {
		c.detail.Checks = map[string]string{}
	}
	// 不在摘要中展示员工、目标门店、工资或其他个人资料。
	label := t.personnelTitle()
	if t.owners.docket.Kind == "MOVE" && t.body.moveLabel() != "" {
		label = t.body.moveLabel()
	}
	stage := map[string]string{"PENDING": "审批中", "BLOCKED": "审批卡住", "APPROVED": "待生效", "DRAFT": "待提交"}[t.Value.State]
	if t.execution != nil && t.execution.State == "BLOCKED" {
		stage = "生效受阻"
	}
	if stage == "" {
		stage = "办理中"
	}
	c.detail.Checks["conflict."+id] = label + " · " + stage
}
