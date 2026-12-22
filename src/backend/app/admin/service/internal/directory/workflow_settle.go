package directory

import (
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
)

// closeDispatch 回查有确定结果后，与本次回查同事务结清原派发，保留受理事件不变。
func (t *ticket) closeDispatch(version int64) error {
	a, ref := t.Actor, caseRef(t.row.CaseID)
	c, err := t.Tx.HcmCommand.Query().Where(
		hcmcommand.TenantID(int64(a.TenantID)), hcmcommand.BookID(a.BookID),
		hcmcommand.ActionCode("WF_DISPATCH"), hcmcommand.Outcome("ACCEPTED"),
		hcmcommand.ObjectKey(ref), hcmcommand.ResultRef(ref)).Only(t.ctx)
	if err != nil || !t.matchesDispatch(c, version) {
		return ErrConflict
	}
	return t.Tx.HcmCommand.UpdateOne(c).Where(hcmcommand.Outcome("ACCEPTED")).SetOutcome("COMPLETED").Exec(t.ctx)
}

// matchesDispatch 仅允许结清同一原单、修订和执行版本的唯一受理记录。
func (t *ticket) matchesDispatch(c *ent.HcmCommand, version int64) bool {
	row, err := t.Tx.HcmEvent.Query().Where(
		hcmevent.TenantID(c.TenantID), hcmevent.BookID(t.Actor.BookID), hcmevent.CommandID(c.ID),
		hcmevent.ActorKey(c.ActorKey), hcmevent.TraceID(c.TraceID), hcmevent.EventCode(c.ActionCode),
		hcmevent.ObjectKey(c.ObjectKey), hcmevent.Outcome("ACCEPTED"), hcmevent.NewVersion(version)).Only(t.ctx)
	if err != nil {
		return false
	}
	r := &api.WorkReceipt{}
	l := workLog{Receipt: r}
	return json.Unmarshal(row.Details, &l) == nil && l.Revision == t.Value.Number && r.Revision == l.Revision &&
		r.CaseId == t.row.CaseID && r.Execution == "CHECKING"
}
