// 集成编辑保留单独的分配命令和审计，不另发确认票据。
package allocation

import (
	"encoding/json"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// recordBatch 同一外层请求键按角色和账号区分，所有事件共享一次企业版本增量。
func (b *editorChanges) recordBatch(assigned map[int64]int64) error {
	next := b.guard + 1
	commands := make([]*ent.HcmCommandCreate, 0, len(b.inputs))
	details := make(map[string][]byte, len(b.inputs))
	// 先准备所有回执。原记录的编号始终来自写入前的视图。
	for _, in := range b.inputs {
		c := &api.AllocationConfirm{RoleId: in.RoleId, UserId: in.UserId, Action: in.Action, RequestKey: in.RequestKey}
		id := int64(in.RoleId)
		receipt := &api.AllocationReceipt{RecordId: assigned[id], GuardVersion: next, Action: in.Action}
		raw, err := json.Marshal(history{Input: in, Prior: b.views[id].AssignmentIDs, Result: receipt})
		if err != nil {
			return err
		}
		details[object(c)] = raw
		commands = append(commands, b.command(c, fmt.Sprintf("%x", b.checks[in.RoleId]), next))
	}
	// 执行一次批量受理，每个角色独立留下业务事件。
	rows, err := b.tx.HcmCommand.CreateBulk(commands...).Save(b.ctx)
	if err != nil {
		return err
	}
	return b.batchEvents(rows, details, next)
}

// batchEvents 按稳定对象键匹配，不依赖数据库生成的编号顺序。
func (b *editorChanges) batchEvents(rows []*ent.HcmCommand, details map[string][]byte, next int64) error {
	events := make([]*ent.HcmEventCreate, 0, len(rows))
	// 任一对应关系不完整时整次办理回滚。
	for _, cmd := range rows {
		raw, ok := details[cmd.ObjectKey]
		if !ok || cmd.ID <= 0 {
			return roles.ErrConflict
		}
		events = append(events, b.event(cmd, raw, next))
		delete(details, cmd.ObjectKey)
	}
	if len(details) > 0 {
		return roles.ErrConflict
	}
	return b.tx.HcmEvent.CreateBulk(events...).Exec(b.ctx)
}
