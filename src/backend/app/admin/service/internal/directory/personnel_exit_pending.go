// 已确认离职延后至今天或以后，沿用本次批准建立唯一的新受理和执行。
package directory

import (
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// pendingApproval 复制授权范围和规则，不能复用原提交人或擅自增加审批步骤。
func (v *exitReview) pendingApproval(t *approvalTicket) (*approvalTicket, error) {
	a := t.Value.Submitter
	d := *t.owners.docket
	d.Kind, d.Stage = "EXIT", "SUBMIT"
	o := &caseOwners{docket: &d, people: t.owners.people, assigned: map[int64]flow.Actor{a.BindingID: a}}
	n := &approvalTicket{ticket: &ticket{workSession: v.workSession}, owners: o, aliases: t.aliases, rulesPER: t.rulesPER, fixed: t.fixed,
		pool: &personnelTaskPool{docket: &d}, body: approvalPayload{entryPayload: t.body.entryPayload, SourceSystem: t.body.SourceSystem}}
	// 新修订只采用更正结果，不再以更正申请的身份参加审批。
	n.body.ExitLink = nil
	n.body.Key = orgDigest(t.row.ID, t.row.AcceptNo, t.Value.Frozen, v.cut.ID)
	n.Value = flow.Revision{Number: 1, Version: 2, State: "APPROVED", Owner: a, Submitter: a, Frozen: t.Value.Frozen}
	if err := n.freezePending(v, t); err != nil {
		return nil, err
	}
	e, err := n.readExecution()
	if err != nil {
		return nil, err
	}
	v.restore.check.Pending = perstore.ExitIssue{Revision: n.row, Row: n.execution, Value: e.current}
	return n, nil
}

// freezePending 新执行号与新截止独立，快照保留本次批准、原离职原因和交接来源。
func (n *approvalTicket) freezePending(v *exitReview, t *approvalTicket) error {
	schedule := v.arrangement()
	schedule.State, schedule.LastDay = "PENDING", v.link.Last
	st, err := schedule.At(v.Now)
	if err != nil || st.OffRoster {
		return ErrConflict
	}
	// 原始说明、工作和清单保留在新单。
	if n.body.ExitItemsFrom == 0 {
		n.body.ExitItemsFrom = v.row.ID
	}
	p := *v.body.Term
	p.Last, p.Day = v.link.Last, st.Until
	n.body.Term, n.body.Data = &p, &api.PersonnelDraftData{ArrivalDate: &p.Day, EmployerKey: &p.Company}
	n.body.Digest = orgDigest(n.body.Key, p)
	n.day, err = time.Parse(time.DateOnly, p.Day)
	if err != nil {
		return err
	}
	// 不重新解析候选，实际签署人就是本次更正批准人。
	n.Value.Frozen.EffectiveAt = st.Cutoff
	n.Value.Frozen.Digest = orgDigest(t.Value.Frozen, n.body.entryPayload, n.Value.Submitter, t.body.Approved)
	return n.writePending(v, t)
}

// writePending 复用批准持久化，登记指向原确认并列明批准来源。
func (n *approvalTicket) writePending(v *exitReview, t *approvalTicket) error {
	if err := n.createExitCase(v.record.ID); err != nil {
		return err
	}
	v.proof = orgDigest(t.row.ID, t.row.AcceptNo, t.Value.Frozen, n.Value.Frozen)
	if err := n.registerExit(v, map[string]any{"approval": t.row.ID, "acceptance": t.row.AcceptNo, "prior": v.cut.ID, "link": v.link}); err != nil {
		return err
	}
	if err := n.bumpCase(); err != nil {
		return err
	}
	if err := n.saveProgress("SUBMIT"); err != nil {
		return err
	}
	return n.readyEntry()
}

// activatePending 更正已经实际采用，原指针封存后才准新安排接手。
func (n *approvalTicket) activatePending(t *approvalTicket, cmd *ent.HcmCommand) error {
	if err := n.claimEntry(); err != nil {
		return err
	}
	if err := n.recordHandler(cmd); err != nil {
		return err
	}
	d := n.owners.docket
	// 新离职使用本次签署人的真实绑定，不能将审批人写成经办人。
	submit := perstore.DocketParticipant{Docket: d, CommandID: cmd.ID, Actor: n.Value.Submitter, Role: "SUBMITTER"}
	if err := submit.Add(n.ctx, n.Tx); err != nil {
		return err
	}
	if err := n.participate(cmd.ID, "APPROVE", &t.exitReview.restore.check.Principal); err != nil {
		return err
	}
	return n.activateCut(t, cmd)
}

// activateCut 登记和实际指令指向同一新修订，不生成新审批待办。
func (n *approvalTicket) activateCut(t *approvalTicket, cmd *ent.HcmCommand) error {
	d := n.owners.docket
	if err := n.moveDocket(d, "READY"); err != nil {
		return err
	}
	if err := n.instructApproved(); err != nil {
		return err
	}
	if err := n.firstExitCut(cmd, d); err != nil {
		return err
	}
	return n.Tx.HcmPerExitCurrent.Update().Where(c.TenantID(d.TenantID), c.RevisionID(n.row.ID), c.ClosedAtIsNil()).
		SetApprovalID(t.row.ID).SetPriorID(t.exitReview.cut.ID).Exec(n.ctx)
}
