// 隔离旧稿的旁路。兼容期只回查合法的旧确认，不能重建单据或打开旧稿上传。
package directory

import (
	"context"
	"errors"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ErrLegacyDisabled 仅在原权限已验证后返回。
var ErrLegacyDisabled = errors.New("旧入口已停用")

// LegacyUploadAccess 仅核旧授权和原稿归属，禁止落临时文件。
func (a SelfAccess) LegacyUploadAccess(ctx context.Context, q *api.PersonnelDraftRequest) error {
	_, err := a.entryOperation(ctx, "CHECK", q, &entryFiles{})
	return err
}

// LegacyImportReceipt 旧模板只读已完成的同号确认，不调用导入预检或确认的写入步骤。
func (a SelfAccess) LegacyImportReceipt(ctx context.Context, q *api.PersonnelImportConfirmRequest) (*api.PersonnelImportGroupsReply, error) {
	if q.Batch == nil || !validKey(q.CommandId) {
		return nil, roles.ErrInvalid
	}
	r := &applyRun{in: q, importRun: importRun{id: q.Batch.ObjectId, request: q.Batch.RequestId}}
	// 只回查本账套原批次，拒绝将完成回执作为第二次确认。
	err := a.fileWork(ctx, r.id, false, func(x *importSession) error {
		b, err := x.applyBatch(q.Batch)
		if err != nil {
			return err
		}
		return r.identify(x, b)
	})
	if err != nil {
		return nil, err
	}
	if !r.done {
		return nil, ErrLegacyDisabled
	}
	return a.ImportGroups(ctx, q.Batch)
}

// restrictLegacy 新任务有本账当版原单和候选池，旧指派即使补充了历史登记也不转为池。
func (w Workflow) restrictLegacy(t *approvalTicket, action string) bool {
	// 资料更正使用新独立原单，不进入旧关闭入口。
	return t.body.Profile == nil && w.LegacyClosing != nil && t.pool == nil && !w.LegacyClosing(action)
}

// legacyActor 在已锁定的原单上复查原绑定和独立授权。未送审的原稿无需重新选规则。
func (t *approvalTicket) legacyActor(action string) error {
	if t.me == nil || t.entryStore(t.body.Object) != t.body.Store {
		return roles.ErrForbidden
	}
	if t.row.FlowRuleID != nil {
		if err := t.selectRule(); err != nil {
			return err
		}
	}
	return legacyDecision(t.canAct(action))
}

// legacyDecision 停用前先验权，拒绝时不触发原流程写入。
func legacyDecision(allowed bool) error {
	if !allowed {
		return roles.ErrForbidden
	}
	return ErrLegacyDisabled
}

// legacyActions 仅过滤旧指派并在生成工作台快照之前完成，不另查一遍授权和原单。
func (w Workflow) legacyActions(t *approvalTicket, item *api.WorkItem) {
	if w.LegacyClosing != nil && t.pool == nil {
		item.Actions = slices.DeleteFunc(item.Actions, func(a string) bool { return !w.LegacyClosing(a) })
	}
}

// allowedEntry 旧执行操作不得重开或续发，合法收尾和新流程仍交给原指令判定。
func (w Workflow) allowedEntry(t *entryExecution, q *api.PersonnelApprovalAction, write bool) (*api.PersonnelApprovalReceipt, error) {
	if w.restrictLegacy(t.approvalTicket, q.Action) {
		return nil, legacyDecision(t.entryOperator(q.Action))
	}
	return t.entryCommand(q, write)
}
