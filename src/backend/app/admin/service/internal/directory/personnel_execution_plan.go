// 执行处置沿用原单命令和审计，不允许通过查询重发指令。
package directory

import (
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// planEntry 仅在版本、原批准及当前依赖均与预览一致时受理。
func (t *entryExecution) planEntry(q *api.PersonnelApprovalAction, req flow.Request, write bool) (*api.PersonnelApprovalReceipt, error) {
	if err := t.inspectEntry(q.Action); err != nil {
		return nil, err
	}
	next, err := t.executionStep(q, 1)
	if err != nil {
		return nil, err
	}
	t.proof = orgDigest(t.Guard, t.current, q.Action, q.Reason, workActor(t.me), t.gate, t.facts, next)
	if !write {
		out := t.receipt()
		out.Proof = t.proof
		return out, nil
	}
	// 确认内容不能替换预览依据。
	if t.proof != q.Proof {
		return nil, ErrConflict
	}
	return t.writeEntry(q, req)
}

// executionStep 只允许执行服务核查已登记的尝试。
func (t *entryExecution) executionStep(q *api.PersonnelApprovalAction, id int64) (flow.Execution, error) {
	if q.Action == "CHECK" {
		if !t.facts.Service {
			return t.current, ErrForbidden
		}
		_, _, err := per.EntryQuery(t.current)
		return t.current, err
	}
	if q.Action == "CANCEL" {
		return t.cancelEntry()
	}
	return t.advanceEntry(q, id)
}

// advanceEntry 已有尝试须先登记独立终止意图。
func (t *entryExecution) advanceEntry(q *api.PersonnelApprovalAction, id int64) (flow.Execution, error) {
	c := flow.Command{Action: q.Action, ExpectedVersion: t.current.Version, At: t.Now, Authorized: true, Reason: q.Reason, CommandID: id}
	c.EvidenceRef = orgDigest(t.current.Identity, t.Value.Owner, t.ended, t.facts.Evidence)
	// 只有未尝试或能联系原处理方的指令才可登记终止。
	if q.Action == "TERMINATE" && t.current.AttemptNo > 0 && !t.facts.Service {
		return t.current, ErrForbidden
	}
	next, err := per.GateEntry(t.current, c, t.gate)
	if err == nil && next.State == "BLOCKED" && q.Action == "DISPATCH" {
		next.IssueCode = t.entryIssue()
	}
	return next, err
}

// writeEntry 登记命令、状态与审计同事务。回查只按原号。
func (t *entryExecution) writeEntry(q *api.PersonnelApprovalAction, req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	cmd, err := t.workSession.record(req, t.revisionRef(), "ACCEPTED")
	if err != nil {
		return nil, err
	}
	next, err := t.executionStep(q, cmd.ID)
	if err != nil {
		return nil, err
	}
	// 核对不允许创建新的待投递意图。
	if q.Action == "CHECK" {
		return t.receiveEntry(cmd, t.queryMode())
	}
	if err = t.saveEntry(cmd, next); err != nil {
		return nil, err
	}
	// 先落库，事务外再决定是否联系处理方。
	if next.State == "CHECKING" {
		t.delivery = &entryDelivery{caseID: t.record.ID, command: cmd, state: next, processor: t.processor}
	}
	return t.receipt(), nil
}

// saveEntry 未知结果保留当前版本，同时登记核对事件。
func (t *entryExecution) saveEntry(cmd *ent.HcmCommand, next flow.Execution) error {
	if next != t.current {
		// 入职用途随原单办结而结束，先在投递事务内复核免占依据。
		if next.State == "APPLIED" && t.local != nil {
			if err := t.local.prepareExemption(cmd.ID); err != nil {
				return err
			}
		}
		if err := t.entryEffects(cmd, next); err != nil {
			return err
		}
		if err := t.persistExecution(next); err != nil {
			return err
		}
	}
	return t.commitEntryResult(cmd, next)
}

// commitEntryResult 本地生效行必须与执行成功事件一同提交。
func (t *entryExecution) commitEntryResult(cmd *ent.HcmCommand, next flow.Execution) error {
	event, err := t.log(cmd, caseRef(t.record.ID), workLog{Revision: t.Value.Number, Before: t.current.Version, After: next.Version, Receipt: next.State, Reason: next.IssueCode, ReasonDigest: t.entryAuditKey(cmd, next)})
	if err == nil && t.term != nil && next.State == "APPLIED" {
		return t.term.persistTerms(cmd.ID, event)
	}
	if err == nil && t.local != nil && next.State == "APPLIED" {
		if err = t.local.persist(cmd.ID, event); err != nil {
			return err
		}
		return t.finishImports()
	}
	return err
}
