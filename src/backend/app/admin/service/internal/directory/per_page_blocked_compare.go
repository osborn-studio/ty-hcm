// 处置页按当前独立资格复核单据，仅展示办理所需的安排和记录。
package directory

import (
	"encoding/json"
	"errors"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
)

// blockedCompare 必须先命中当前处置范围，普通审批人不能借查询标志越过审批步骤。
func (t *approvalTicket) blockedCompare(in *api.PersonnelCompareQuery) (*api.PersonnelCompareReply, error) {
	if t.me == nil || t.owners == nil || !t.matchesDocket(t.owners.docket) {
		return nil, ErrForbidden
	}
	i := t.approvalItem()
	if i == nil || !canResolveDesk(i) || t.owners.excluded(t.me.Person, t.aliases) || !t.independentHandler(workActor(t.me)) {
		return nil, ErrForbidden
	}
	if in.RevisionNo != fmt.Sprint(i.Revision) || in.ExpectedVersion != fmt.Sprint(i.Version) {
		return nil, ErrConflict
	}
	// 资料与执行资格分别复核，不能复用审批原件权限。
	p := t.deskRow(i)
	return p.readBlockedComparison()
}

// readBlockedComparison 资料只在资格和版本都通过后读取。
func (p *pageTicket) readBlockedComparison() (*api.PersonnelCompareReply, error) {
	t := p.t
	if p.row.EffectiveOn == "" {
		p.row.EffectiveOn = t.body.Data.GetArrivalDate()
	}
	if err := t.pageFacts([]*pageTicket{p}); err != nil {
		return nil, err
	}
	if err := t.pageValues([]*pageTicket{p}); err != nil {
		return nil, err
	}
	return p.blockedComparison()
}

// blockedComparison 用批准时冻结的安排，不回传工资、照片、账号或核实原文。
func (p *pageTicket) blockedComparison() (*api.PersonnelCompareReply, error) {
	t, i := p.t, p.item
	c := comparison{approvalTicket: t, doc: p.doc, detail: &api.PersonnelComparison{Kind: p.blockedDocument(), Generation: i.Generation}}
	if err := c.loadFields(); err != nil {
		return nil, err
	}
	if err := c.history(); err != nil {
		return nil, err
	}
	// 每一步权限以当前单据为准。
	after, err := p.blockedFields(c.base.Allows)
	if err != nil {
		return nil, err
	}
	c.detail.After = after
	c.detail.Actions, err = p.blockedActions()
	if err != nil {
		return nil, err
	}
	return p.compareReply(&c), nil
}

// compareReply 把可见的姓名和业务日期放在统一的详情位置。
func (p *pageTicket) compareReply(c *comparison) *api.PersonnelCompareReply {
	out := &api.PersonnelCompareReply{Comparison: c.detail, Name: p.row.EmployeeName, StaffNo: p.row.StaffNo, Position: p.row.PositionName}
	out.Date = compareText(c.detail.After["date"])
	return out
}

// blockedFields 只投影当前审批资料版允许显示的项。
func (p *pageTicket) blockedFields(allows func(string, string, bool) bool) (map[string]string, error) {
	d := p.t.body.Data
	k := data.NameKeys{Company: p.doc.CompanyKey, Store: p.t.body.Store, Position: d.GetPositionKey(), Relation: d.GetRelation(), PayGroup: d.GetPayGroup()}
	names, err := p.t.compareLabels(p.row.EffectiveOn, []data.NameKeys{k})
	if err != nil {
		return nil, err
	}
	n := names[0]
	result := map[string]string{}
	// 缺少冻结依据时不推算余额。
	for key, value := range map[string]string{"company": n.Company, "store": n.Store, "position": n.Position, "relation": n.Relation, "date": p.row.EffectiveOn, "payGroup": n.PayGroup} {
		if value != "" && allows("approvalView", key, false) {
			result[key] = value
		}
	}
	if allows("approvalView", "balance", false) {
		p.blockedSeat(result)
	}
	return result, nil
}

// blockedSeat 已送审的单据仅按冻结预占或免占结论展示。
func (p *pageTicket) blockedSeat(out map[string]string) {
	var frozen struct{ Seat perstore.SeatProof } // 原批准编制依据
	if json.Unmarshal(p.t.row.Snapshot, &frozen) != nil || frozen.Seat.Arrival == "" {
		return
	}
	out["seat"] = "占用 1 个，继续保留"
	if frozen.Seat.ExemptOffer != 0 {
		out["seat"] = "免占编制"
	}
}

// blockedActions 结果未明只能回查，不签发继续或终止凭据。
func (p *pageTicket) blockedActions() ([]string, error) {
	if numberWaiting(p.item) {
		return nil, nil
	}
	if p.item.Execution == "" {
		return slices.DeleteFunc(slices.Clone(p.item.Actions), func(a string) bool { return a != "REASSIGN" && a != "SUSPEND" && a != "EXCEPTION_RETURN" }), nil
	}
	if p.item.Execution == "CHECKING" || p.t.execution.TerminateCommandID != nil {
		return []string{"CHECK"}, nil
	}
	// 同一原单在解除阻碍后优先恢复，未解除才核实是否可以终止。
	restore, err := p.previewClosure("RESTORE")
	if err != nil || restore {
		return blockedChoice("RESTORE", restore), err
	}
	stop, err := p.previewClosure("TERMINATE")
	return blockedChoice("TERMINATE", stop), err
}

// blockedChoice 未通过复核时整个动作省略。
func blockedChoice(action string, ok bool) []string {
	if ok {
		return []string{action}
	}
	return nil
}

// previewClosure 共用正式执行前的资格、旧尝试、报到和锁期核对，绝不登记命令。
func (p *pageTicket) previewClosure(action string) (bool, error) {
	t, err := p.t.readExecution()
	if err != nil {
		return false, err
	}
	if !t.entryOperator(action) {
		return false, t.endErr
	}
	t.processor, _ = t.ctx.Value(entryProcessorKey{}).(EntryProcessor)
	q := &api.PersonnelApprovalAction{Action: action, CaseId: p.row.CaseId, RevisionNo: p.row.RevisionNo, ExpectedVersion: p.row.Version, Generation: p.item.Generation, ExecutionVersion: p.row.ExecutionVersion}
	// 只用于判定能否发起，实际原因和依据仍由本人填写并重新预览。
	if action == "TERMINATE" {
		q.Reason = "核实终止条件"
	}
	_, err = t.entryCommand(q, false)
	if errors.Is(err, ErrConflict) || errors.Is(err, ErrForbidden) || errors.Is(err, roles.ErrConflict) || errors.Is(err, roles.ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}
