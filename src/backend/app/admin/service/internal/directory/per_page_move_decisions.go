// 只对可见且等待生效的异动批量核实取消和当前锁期。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/flowstore"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// moveDecisions 同一次列表只增加一次取消和两次锁期查询。
func (x *workSession) moveDecisions(rows []*pageTicket) error {
	var ids []int64
	var companies []string
	pages := map[int64]*pageTicket{}
	for _, p := range rows {
		if p.doc.Kind != "MOVE" || p.t.execution == nil || p.t.execution.State != "READY" || p.t.body.Term == nil {
			continue
		}
		ids = append(ids, p.doc.RevisionID)
		pages[p.doc.RevisionID] = p
		companies = append(companies, p.doc.CompanyKey)
		if other := p.t.body.Term.OtherSide(); other != nil {
			companies = append(companies, other.Company)
		}
	}
	// 只在实际存在当前指令时查首签。
	if err := x.waitingDecisions(ids, pages); err != nil || len(ids) == 0 {
		return err
	}
	return x.lockedMoves(companies, pages)
}

// waitingDecisions 首签绑定同一执行版本，陈旧的提议不能确认。
func (x *workSession) waitingDecisions(ids []int64, pages map[int64]*pageTicket) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := x.Tx.HcmPerDecision.Query().Where(d.TenantID(int64(x.Actor.TenantID)), d.BookID(x.Actor.BookID), d.RevisionIDIn(ids...), d.Kind("CANCEL"), d.State("WAITING")).All(x.ctx)
	if err != nil {
		return err
	}
	for _, v := range rows {
		p := pages[v.RevisionID]
		if currentProposal(p.t.execution, v) {
			p.waitingCancel = v
		}
	}
	return nil
}

// currentProposal 待确认的提议不能跨修订或复用旧执行。
func currentProposal(e *ent.HcmExecution, v *ent.HcmPerDecision) bool {
	return e != nil && v != nil && valueOf(v.ExecutionID) == e.ID && valueOf(v.ExecutionVersion) == e.Version
}

// lockedMoves 业务码、接收公司和实际改写期间与执行前核验一致。
func (x *workSession) lockedMoves(companies []string, pages map[int64]*pageTicket) error {
	all := perstore.MoveLocks{Tenant: int64(x.Actor.TenantID), Book: x.Actor.BookID, At: x.Now}
	if err := all.Load(x.ctx, x.Tx, companies); err != nil {
		return err
	}
	for _, p := range pages {
		if err := p.checkMoveLock(&all); err != nil {
			return err
		}
	}
	return nil
}

// checkMoveLock 使用执行命令的业务类型和期间，不能仅靠生效当天判断。
func (p *pageTicket) checkMoveLock(all *perstore.MoveLocks) error {
	t := p.t
	if t.row.BusinessDate == nil {
		return ErrConflict
	}
	e := entryExecution{approvalTicket: t}
	w := perstore.ExecutionPeriods{Business: e.business(), From: *t.row.BusinessDate, Companies: []string{p.doc.CompanyKey}, Aliases: t.aliases}
	// 接收端发生同一日期的改写。
	if dest := t.body.Term.OtherSide(); dest != nil {
		w.Companies = append(w.Companies, dest.Company)
	}
	if err := executionDates(&w, t.body.Term, nil); err != nil {
		return err
	}
	if err := all.Check(&w); err != nil {
		return err
	}
	p.lockedMove = len(w.Locks) > 0
	return nil
}

// moveOperator 整体复用执行人的范围、办理状态和回避条件。
func (t *approvalTicket) moveOperator(action string) *entryExecution {
	if t.execution == nil || t.execution.State != "READY" {
		return nil
	}
	e, err := flowstore.Read(t.execution, t.Value.Owner.PersonKey)
	if err != nil || !t.validInstruction(e) {
		return nil
	}
	x := &entryExecution{approvalTicket: t, current: e}
	if !x.entryOperator(action) {
		return nil
	}
	return x
}

// canCheckMove 等待生效但尚未到期也能由有执行权的独立人员核查。
func (p *pageTicket) canCheckMove(action string) bool { return p.t.moveOperator(action) != nil }

// cancelConfirm 首签失权或同一自然人不能借另一绑定复核。
func (p *pageTicket) cancelConfirm() bool {
	x := p.t.moveOperator("CONFIRM_CANCEL")
	if x == nil || p.waitingCancel == nil {
		return false
	}
	var r flow.PersonnelExecutionReview
	x.cancellationActors(&r, p.waitingCancel)
	return r.ProposerAuthorized && r.Proposer.PersonKey != x.partyRoot(x.me.Person) && x.partyRoot(x.me.Person) != x.partyRoot(p.doc.SubjectKey)
}
