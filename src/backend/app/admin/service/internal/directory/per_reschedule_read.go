// 改期回读按本次命令反查关联单，结束后也能读取原结果。
package directory

import (
	"context"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
)

// ReadReschedule 只回本次请求对应的改期，未知或他人口径均归冲突。
func (w Workflow) ReadReschedule(ctx context.Context, in *api.RescheduleReadRequest) (*api.RescheduleReadReply, error) {
	id, err := ParseRecordID(in.GetCaseId())
	if err != nil || in.GetRequestId() != "" && !validKey(in.GetRequestId()) {
		return nil, ErrInvalid
	}
	var out *api.RescheduleReadReply
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: id}, false, func(x *workSession) error {
		out, err = x.readDateResult(id, in.GetRequestId())
		return err
	})
	return out, err
}

// readDateResult 权限和原单重读后再按命令参与记录定位子单。
func (x *workSession) readDateResult(id int64, request string) (*api.RescheduleReadReply, error) {
	rows, err := x.approvalTickets(id)
	if err != nil || len(rows) != 1 || !rows[0].canReadDate() {
		return nil, ErrConflict
	}
	t := rows[0]
	scope := data.RescheduleScope{Tenant: int64(x.Actor.TenantID), Book: x.Actor.BookID, Case: id}
	// 只认本次请求人在原单下登记的改期受理。
	cmd, err := t.dateReceipt(scope, request)
	if err != nil || cmd.ActionCode != "PER_RESCHEDULE" || cmd.ObjectKey != caseRef(id) {
		return nil, ErrConflict
	}
	rev, err := x.dateRevision(scope, cmd)
	if err != nil {
		return nil, err
	}
	out, err := x.dateResult(scope, rev)
	if err == nil && t.execution != nil {
		out.RequestId, out.EntryState = cmd.RequestKey, t.execution.State
	}
	return out, err
}

// dateRevision 按受理命令定位首次参与，重放不使用当前在审子单。
func (x *workSession) dateRevision(scope data.RescheduleScope, cmd *ent.HcmCommand) (*ent.HcmRevision, error) {
	part, err := x.Tx.HcmPerInvolvement.Query().Where(hcmperinvolvement.TenantID(scope.Tenant), hcmperinvolvement.BookID(scope.Book),
		hcmperinvolvement.CommandID(cmd.ID), hcmperinvolvement.RoleCode("HANDLER"), hcmperinvolvement.RootCaseID(scope.Case)).Only(x.ctx)
	if err != nil {
		return nil, ErrConflict
	}
	revision := part.RevisionID
	// 子修订只从参与记录给出的编号读取。
	rev, err := x.Tx.HcmRevision.Query().Where(hcmrevision.TenantID(scope.Tenant), hcmrevision.BookID(scope.Book), hcmrevision.ID(revision)).Only(x.ctx)
	if err != nil {
		return nil, ErrConflict
	}
	return rev, nil
}

// dateResult 关联单保留自己的审批和执行结果。
func (x *workSession) dateResult(scope data.RescheduleScope, rev *ent.HcmRevision) (*api.RescheduleReadReply, error) {
	revision := rev.ID
	// 办理稿必须仍是原单下的 ENTRY_DATE 子单。
	doc, err := x.Tx.HcmPerDocket.Query().Where(hcmperdocket.TenantID(scope.Tenant), hcmperdocket.BookID(scope.Book),
		hcmperdocket.RevisionID(revision), hcmperdocket.Kind("ENTRY_DATE"), hcmperdocket.RootCaseID(scope.Case)).Only(x.ctx)
	if err != nil {
		return nil, ErrConflict
	}
	out := &api.RescheduleReadReply{CaseId: fmt.Sprint(doc.CaseID), State: rev.ApprovalState, Day: doc.EffectiveOn.Format(time.DateOnly)}
	// 未批准只回审批状态，不读执行代次。
	if rev.ApprovalState != "APPROVED" {
		return out, nil
	}
	return x.dateExecutionResult(out, rev, scope)
}

// dateExecutionResult 已批未落实与已落实分开，原日和新代只取权威执行。
func (x *workSession) dateExecutionResult(out *api.RescheduleReadReply, rev *ent.HcmRevision, scope data.RescheduleScope) (*api.RescheduleReadReply, error) {
	// 子单执行必须由子修订持有。
	exec, err := x.Tx.HcmExecution.Query().Where(hcmexecution.TenantID(scope.Tenant), hcmexecution.BookID(scope.Book), hcmexecution.RevisionID(rev.ID)).Only(x.ctx)
	if err != nil {
		return nil, ErrConflict
	}
	out.State = exec.State
	// 已落实的历史结果按本次改期执行查询，已封代也可以回读。
	if exec.State == "APPLIED" {
		instr, err := data.ReadInstructionByAmend(x.ctx, x.Tx.Client(), data.InstructionAmendQuery{Tenant: scope.Tenant, Book: scope.Book, Amend: exec.ID})
		if err != nil {
			return nil, dateConflict(err)
		}
		out.OriginalDay = instr.EffectiveDay.Format(time.DateOnly)
		out.Generation = fmt.Sprint(instr.Generation)
	}
	// 未落实前不投影新日期，避免把批准当作生效。
	if exec.State != "APPLIED" {
		out.Day = ""
	}
	return out, nil
}
