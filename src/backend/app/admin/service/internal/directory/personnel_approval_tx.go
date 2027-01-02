// 审批与真实确认共用人事命令事务，未明提交仅走主库重新核权和回查。
package directory

import (
	"context"
	"errors"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// runPERAction 先查原单涉及的账号，企业锁内核对后才能开启审批会话。
func (w Workflow) runPERAction(ctx context.Context, id int64, write bool, fn func(*workSession) error) error {
	return w.runPERScope(ctx, &data.PERApprovalScope{Case: id}, write, fn)
}

// runPERScope 预览也会核查合并和清退的真实权限，先取同序锁。预览不创建命令或事件。
func (w Workflow) runPERScope(ctx context.Context, scope *data.PERApprovalScope, write bool, fn func(*workSession) error) error {
	a := w.Editor.Actor
	scope.Tenant, scope.Book = int64(a.TenantID), a.BookID
	var cmd *perstore.Command
	if write {
		cmd = &perstore.Command{}
	}
	work := commandWork{cmd: cmd, preview: !write, op: roles.AccountOperation{Write: true, Related: approvalSubjects(scope), Run: w.perActionWork(scope, cmd, fn)}}
	err := workError(work.execute(ctx, SelfAccess{User: w.User, Store: w.Editor.Access}, a))
	// 无办理绑定时不暴露另一账套是否有此原单。
	if errors.Is(err, roles.ErrWorkBinding) {
		return roles.ErrNotFound
	}
	// 真正无权只记空详情的安全事件。密封设施故障不属于无权，整个业务事务回滚。
	if errors.Is(err, ErrForbidden) {
		return w.refusal(ctx)
	}
	return err
}

// perActionWork 重试时丢弃上次的权限、委托、草稿和决定，按同一锁序重新读取。
func (w Workflow) perActionWork(scope *data.PERApprovalScope, cmd *perstore.Command, fn func(*workSession) error) func(context.Context, *ent.Tx, roles.AccountSnapshot) error {
	return func(ctx context.Context, tx *ent.Tx, v roles.AccountSnapshot) error {
		if cmd == nil || !cmd.LookupOnly() {
			if err := checkPersonnelLock(scope.Lock(ctx, tx)); err != nil {
				return err
			}
		}
		x := &workSession{command: cmd, subject: w.User, ctx: ctx, Editor: roles.Editor{Actor: w.Editor.Actor, Tx: tx, AccountSnapshot: v}}
		if err := x.begin(w, false); err != nil {
			return err
		}
		return fn(x)
	}
}

// approvalActor 回查仍按原任务代次核对当时的委托。授权失效时不允许改作本人直接办理。
func (t *approvalTicket) approvalActor(q *api.PersonnelApprovalAction) (string, error) {
	key := t.personnelActor(t.me.BindingID)
	if q.Action != "APPROVE" && q.Action != "RETURN" {
		return key, nil
	}
	if t.pool != nil {
		return t.poolActor(q, key)
	}
	// 原号先按受理时的绑定和请求摘要查命令。回读资料前再核原节点与委托。
	if actor, err := t.oldDecisionActor(q, key); err != nil || actor != "" {
		return actor, err
	}
	// 新决定只使用当前开放的指派，前一步同代委托不能代替本步。
	for _, row := range t.tasks {
		if row.State != "OPEN" || row.StepNo != t.Value.Step || row.Generation != q.Generation {
			continue
		}
		if valueOf(row.AssigneeBindingID) == t.me.BindingID && row.DelegationID != nil {
			return t.delegatedApprovalActor(key, row)
		}
	}
	return key, nil
}

// delegatedApprovalActor 只有仍有效且两端绑定相同的委托能使用原命令域。
func (t *approvalTicket) delegatedApprovalActor(key string, row *ent.HcmTask) (string, error) {
	for _, d := range t.delegates {
		if t.delegationIDs[orgDigest(d)] == *row.DelegationID && d.Delegate == workActor(t.me) {
			return fmt.Sprintf("%s:d:%d:p:%d", key, *row.DelegationID, d.Principal.BindingID), nil
		}
	}
	// 非终态任务换代时沿用原冲突分类。
	if row.State != "APPROVED" && row.State != "RETURNED" && row.Generation != t.Value.Generation {
		return "", ErrConflict
	}
	return "", ErrForbidden
}

// approvalSubjects 每笔事务首次查键不带上轮结果，同一事务的第二次查键比对锁前完整集合。
func approvalSubjects(scope *data.PERApprovalScope) func(context.Context, *ent.Tx) ([]uint32, error) {
	var checked *ent.Tx
	return func(ctx context.Context, tx *ent.Tx) ([]uint32, error) {
		before := *scope
		users, err := scope.Related(ctx, tx)
		if err == nil && checked == tx && !scope.SameKeys(before) {
			return nil, roles.ErrWorkSetChanged
		}
		checked = tx
		return users, err
	}
}
