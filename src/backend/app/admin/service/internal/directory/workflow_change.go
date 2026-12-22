package directory

import (
	"context"
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/flow"

	"strings"
)

// Change 原单受理与执行投递分开提交，回执不明时只按原编号核对。
func (w Workflow) Change(ctx context.Context, q *api.WorkAction) (*api.WorkReceipt, error) {
	var receipt *api.WorkReceipt
	var dispatch bool
	err := w.run(ctx, false, true, func(x *workSession) error {
		var err error
		receipt, dispatch, err = x.change(q)
		return err
	})
	if err != nil {
		return nil, err
	}
	if !dispatch {
		return receipt, nil
	}
	return w.deliver(ctx, q, receipt)
}

// change 同号只重放原受理结果，决不重复调用业务处理器。
func (x *workSession) change(q *api.WorkAction) (*api.WorkReceipt, bool, error) {
	if x.me == nil {
		return nil, false, ErrForbidden
	}
	if q == nil || !validKey(q.RequestKey) || !validKey(q.Action) || len(q.Action) > 32 {
		return nil, false, ErrInvalid
	}
	req := x.request(q.Action, q.RequestKey, caseRef(q.CaseId), q)
	c, err := x.prior(req)
	if err != nil {
		return nil, false, err
	}
	if c != nil {
		out, err := x.replayWork(c)
		return out, false, err
	}
	return x.perform(q, req)
}

// replayWork 旧号不能绕开当前权限。执行类请求返回当前已核对结果。
func (x *workSession) replayWork(c *ent.HcmCommand) (*api.WorkReceipt, error) {
	row, err := x.Tx.HcmEvent.Query().Where(hcmevent.TenantID(int64(x.Actor.TenantID)), hcmevent.BookID(x.Actor.BookID), hcmevent.CommandID(c.ID)).
		Order(ent.Desc(hcmevent.FieldID)).First(x.ctx)
	if err != nil {
		return nil, err
	}
	out := &api.WorkReceipt{}
	data := workLog{Receipt: out}
	if json.Unmarshal(row.Details, &data) != nil || out.CaseId < 1 {
		return nil, ErrConflict
	}
	return x.verifyReplay(row.ID, out)
}

// finish 回执不含原单原文或候选人名。
func (t *ticket) finish(c *ent.HcmCommand, q *api.WorkAction) (*api.WorkReceipt, bool, error) {
	v := t.Value
	ref := caseRef(t.row.CaseID)
	out := &api.WorkReceipt{CaseId: t.row.CaseID, Revision: v.Number, Version: v.Version, State: v.State, AcceptNo: valueOf(t.row.AcceptNo), Issue: v.IssueCode}
	l := workLog{Revision: v.Number, Before: q.Version, After: v.Version, ReasonDigest: orgDigest(strings.TrimSpace(q.Reason)), Receipt: out}
	if t.execution != nil {
		t.executionResult(out)
		l.Before, l.After = q.ExecutionVersion, t.execution.Version
	}
	l.Reason = out.Issue
	id, err := t.log(c, ref, l)
	out.EventId = id
	return out, q.Action == "DISPATCH" && out.Execution == "CHECKING", err
}

// executionResult 区分批准、实际生效和受阻。
func (t *ticket) executionResult(out *api.WorkReceipt) {
	e := t.execution
	out.Execution, out.ResultRef, out.Issue = e.State, valueOf(e.ResultRef), valueOf(e.IssueCode)
}

// perform 只处理首次受理的请求。
func (x *workSession) perform(q *api.WorkAction, req flow.Request) (*api.WorkReceipt, bool, error) {
	t, err := x.forAction(q)
	if err != nil {
		return nil, false, err
	}
	if err = t.match(q); err != nil {
		return nil, false, err
	}
	if t.execution != nil && q.Action != "REVISE" {
		return t.execute(q, req)
	}
	if err = t.decide(q); err != nil {
		return nil, false, err
	}
	ref := caseRef(t.row.CaseID)
	c, err := x.record(req, ref, "COMPLETED")
	if err != nil {
		return nil, false, err
	}
	return t.finish(c, q)
}

// verifyReplay 回放前核对当前请求人的权限。
func (x *workSession) verifyReplay(id int64, out *api.WorkReceipt) (*api.WorkReceipt, error) {
	t, _, err := x.find(out.CaseId, out.Revision)
	if err != nil {
		return nil, err
	}
	if !t.visible() {
		return nil, ErrForbidden
	}
	out.EventId = id
	if out.Execution != "" && t.execution != nil {
		t.executionResult(out)
	}
	return out, nil
}
