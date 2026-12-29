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
			c.detail.Conflicts = append(c.detail.Conflicts, fmt.Sprint(t.row.CaseID))
		}
	}
	slices.Sort(c.detail.Conflicts)
	return nil
}
