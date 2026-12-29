// 到岗回读按当前执行、原事实和办理身份裁剪。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	cmd "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	fact "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	check "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	seat "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/flowstore"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/perstore"
	"google.golang.org/protobuf/proto"
	"slices"
)

// handlerFollowup 经办可处理原单消息和异议，不借此打开查验证件。
func (v *ArrivalWork) handlerFollowup() (*ArrivalWork, error) {
	e := v.exec
	if !e.currentOwner() || !e.entryHandler() || v.verifyOpen() != nil {
		return nil, ErrForbidden
	}
	return v, nil
}

// arrivalDetails 同一事务读取本人命令，别人的请求键不能用于回查。
func (v *ArrivalWork) arrivalDetails(rows []*ent.HcmPerArrival, out *api.PersonnelArrivalDetailReply) error {
	t := v.ticket
	day, err := orgclock.Day(t.Now, t.team.Book.TimeZone)
	if err != nil {
		return err
	}
	keys, err := v.arrivalRequests(rows)
	if err != nil {
		return err
	}
	out.BusinessDay, out.Zone = day, &t.team.Book.TimeZone
	return v.attachArrival(rows, keys, out)
}

// attachArrival 保留原签署绑定，不能用现任经办姓名替换。
func (v *ArrivalWork) attachArrival(rows []*ent.HcmPerArrival, keys map[int64]*string, out *api.PersonnelArrivalDetailReply) error {
	var ids []int64
	for _, r := range rows {
		ids = append(ids, r.BindingID)
	}
	names, err := pageHandlers(v.ticket.ctx, v.ticket.Tx, uint32(v.docket.TenantID), ids)
	if err != nil {
		return err
	}
	// 每条核实记录保留原始对应关系，不用登记顺序推断。
	for _, row := range rows {
		item := arrivalFactReply(row)
		item.Reason = v.openArrivalReason(row)
		item.RequestId = keys[row.CommandID]
		item.ActorName = proto.String(handlerLabel(names, row.BindingID))
		bindArrival(rows, row, item)
		out.Facts = append(out.Facts, item)
	}
	v.arrivalButtons(rows, out)
	return nil
}

// arrivalRequests 一次查齐本次绑定提交的事实请求。
func (v *ArrivalWork) arrivalRequests(rows []*ent.HcmPerArrival) (map[int64]*string, error) {
	keys := map[int64]*string{}
	if len(rows) == 0 {
		return keys, nil
	}
	t, d := v.ticket, v.docket
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.CommandID)
	}
	// 命令主体包含办理绑定，不能只用人员键比对。
	list, err := t.Tx.HcmCommand.Query().Where(cmd.TenantID(d.TenantID), cmd.BookID(d.BookID), cmd.IDIn(ids...), cmd.ActorKey(t.personnelActor(t.me.BindingID)), cmd.ObjectKey(caseRef(d.CaseID))).Select(cmd.FieldID, cmd.FieldRequestKey).All(t.ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		keys[c.ID] = &c.RequestKey
	}
	return keys, nil
}

// bindArrival 消息可能由亲验覆盖，异议只认明确指向它的有效核实。
func bindArrival(rows []*ent.HcmPerArrival, r *ent.HcmPerArrival, out *api.PersonnelArrivalFact) {
	if r.PriorID != nil {
		out.PriorId = proto.String(fmt.Sprint(*r.PriorID))
	}
	switch r.Kind {
	case "MESSAGE":
		out.Pending = proto.Bool(perstore.ArrivalMessageState(rows, r) == "")
	case "OBJECTION", "MISMATCH":
		out.Pending = proto.Bool(arrivalIssueState(rows, r) == "")
	}
}

// arrivalButtons 经办通知、异议核实和原件复核独立授权。
func (v *ArrivalWork) arrivalButtons(rows []*ent.HcmPerArrival, out *api.PersonnelArrivalDetailReply) {
	t, d, e := v.ticket, v.docket, v.exec
	m := t.team.Members[uint32(d.OwnerMember)]
	out.TakeoverRequired = m == nil || m.BindingID != d.OwnerBindingID || !t.permit(m, "entry", "submit", "DRAFT")
	if h, ok := t.currentHandler(); ok && h == workActor(t.me) && e.entryHandler() {
		out.Actions = append(out.Actions, "NOTICES")
	}
	for _, f := range out.Facts {
		if f.GetPending() && v.verifyOpen() == nil {
			out.Actions = append(out.Actions, "VERIFY_DATE")
			break
		}
	}
	// 执行受阻不能重新开放查验和改期。
	if e.current.State != "READY" || !data.ArrivalWindow(d.Stage, "REPORT") {
		return
	}
	if t.verifyFieldPermit(t.me, "identity.photo", "original", "VERIFY") {
		out.Actions = append(out.Actions, "RECHECK_EXPIRY")
	}
	v.arrivalSteps(rows, out)
}

// arrivalSteps 区分只收到消息、报到未亲验和已亲验。
func (v *ArrivalWork) arrivalSteps(rows []*ent.HcmPerArrival, out *api.PersonnelArrivalDetailReply) {
	t, e := v.ticket, v.exec
	_, day := arrivalState(rows)
	if day == "" && t.canReadDate() && !arrivalAbsenceBlocked(rows) {
		out.Actions = append(out.Actions, "CHANGE_PLAN")
	}
	if !arrivalAbsenceBlocked(rows) && data.ArrivalWindow(v.docket.Stage, "NO_SHOW") && e.entryOperator("NO_SHOW") {
		out.Actions = append(out.Actions, "NO_SHOW")
	}
	if v.open() != nil {
		return
	}
	// 提前查验不代表提前确认原计划生效。
	out.Actions = append(out.Actions, "MESSAGE", "MISMATCH")
	if day == "" {
		out.Actions = append(out.Actions, "REPORT")
	} else {
		out.Actions = append(out.Actions, "INSPECT")
	}
	v.arrivalReady(out)
}

// arrivalReady 代录未确认不能直接送按实改期。
func (v *ArrivalWork) arrivalReady(out *api.PersonnelArrivalDetailReply) {
	t, e := v.ticket, v.exec
	if !t.proxyReady() {
		return
	}
	if t.rescheduleArrivalPermit() {
		out.Actions = append(out.Actions, "ACTUAL_DATE")
	}
	if !e.Now.Before(e.current.DueAt) {
		out.Actions = append(out.Actions, "ARRIVED")
	}
}

// arrivalResult 原单终态不开放到岗详情，只用同人同单原请求号回查执行结果。
func (x *workSession) arrivalResult(id int64, key string) (*api.PersonnelArrivalDetailReply, error) {
	if !validKey(key) {
		return nil, ErrInvalid
	}
	e, err := x.executionTicket(id)
	if err != nil {
		return nil, err
	}
	if e.owners == nil || e.owners.docket.Kind != "ENTRY" || e.partyRoot(e.me.Person) == e.partyRoot(e.owners.docket.SubjectKey) {
		return nil, ErrForbidden
	}
	// 只能回查本人执行过的这两种命令，不能凭原单号查他人记录。
	c, err := x.Tx.HcmCommand.Query().Where(cmd.TenantID(e.row.TenantID), cmd.BookID(e.row.BookID), cmd.ObjectKey(caseRef(id)), cmd.ActorKey(e.personnelActor(e.me.BindingID)), cmd.ActionCodeIn("PER_NO_SHOW", "PER_DISPATCH"), cmd.RequestKey(key)).Only(x.ctx)
	if err != nil {
		return nil, ErrForbidden
	}
	return e.resultForCommand(c)
}

// resultForCommand 重新核权后仅回原操作状态。
func (e *entryExecution) resultForCommand(c *ent.HcmCommand) (*api.PersonnelArrivalDetailReply, error) {
	out := &api.PersonnelArrivalDetailReply{CaseId: fmt.Sprint(e.row.CaseID), ExecutionState: e.current.State}
	if c.ActionCode == "PER_NO_SHOW" && e.entryOperator("NO_SHOW") {
		return out, e.absenceResult(c, out)
	}
	if c.ActionCode != "PER_DISPATCH" || !e.entryOperator("DISPATCH") {
		return nil, ErrForbidden
	}
	return out, nil
}

// absenceResult 只展示同命令的确认人和有实际释放记录的编制。
func (e *entryExecution) absenceResult(c *ent.HcmCommand, out *api.PersonnelArrivalDetailReply) error {
	d := e.owners.docket
	r, err := e.Tx.HcmPerArrival.Query().Where(fact.TenantID(d.TenantID), fact.BookID(d.BookID), fact.CaseID(d.CaseID), fact.RevisionID(d.RevisionID), fact.CommandID(c.ID), fact.Kind("NO_SHOW"), fact.BindingID(e.me.BindingID)).Only(e.ctx)
	if err != nil {
		return ErrConflict
	}
	names, err := pageHandlers(e.ctx, e.Tx, uint32(d.TenantID), []int64{r.BindingID})
	if err != nil {
		return err
	}
	// 核准退还凭据由原执行关闭时生成，包括已落实改期的退占。
	proof := orgDigest(c.ID, e.current.Identity, e.current.TerminateCommandID, e.current.EvidenceRef)
	ok, err := e.Tx.HcmPerSeat.Query().Where(seat.TenantID(d.TenantID), seat.OriginBookID(d.BookID), seat.State("RELEASED"), seat.ReleaseRef(proof)).Exist(e.ctx)
	if err != nil {
		return err
	}
	out.ConfirmedBy = proto.String(handlerLabel(names, r.BindingID))
	out.ReleasedSeats = &ok
	return nil
}

// arrivalPending 只查本版未被处理的事实，不以最近一条覆盖全部消息。
func (p *pageTicket) arrivalPending(rows []*ent.HcmPerArrival) bool {
	for _, r := range rows {
		if r.RevisionID != p.doc.RevisionID {
			continue
		}
		item := &api.PersonnelArrivalFact{}
		bindArrival(rows, r, item)
		if item.GetPending() {
			return true
		}
	}
	return false
}

// verifyArrivalButton 即使当前受阻，也须单独判断消息核实权。
func (p *pageTicket) verifyArrivalButton() {
	t := p.t
	if !p.pendingArrival || p.duty == "takeover" || t.execution == nil || slices.Contains(p.row.Actions, "VERIFY_DATE") {
		return
	}
	current, err := flowstore.Read(t.execution, t.Value.Owner.PersonKey)
	if err != nil || !t.validInstruction(current) {
		return
	}
	e := &entryExecution{approvalTicket: t, current: current}
	v := ArrivalWork{ticket: t, docket: p.doc, exec: e}
	if e.partyRoot(e.me.Person) != e.partyRoot(p.doc.SubjectKey) && v.verifyOpen() == nil {
		p.row.Actions = append(p.row.Actions, "VERIFY_DATE")
	}
}

// inspectionReply 只读本次亲验指向的查验结果，不在关闭查验后重新打开资料页。
func (v *ArrivalWork) inspectionReply(row *ent.HcmPerArrival) (*api.PersonnelArrivalReceipt, error) {
	t := v.ticket
	out := v.receipt(row, "INSPECTED")
	r, err := t.Tx.HcmPerArrivalCheck.Query().Where(check.TenantID(row.TenantID), check.BookID(row.BookID), check.RevisionID(row.RevisionID), check.InspectionID(row.ID), check.CommandID(row.CommandID)).Only(t.ctx)
	if ent.IsNotFound(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if len(r.Blocks) > 2 {
		out.Issue = proto.String("PER_PERIOD_LOCK")
	}
	return out, nil
}
