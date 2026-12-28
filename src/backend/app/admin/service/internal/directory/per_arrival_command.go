// 报到、亲验与消息待核共用一个锁内受理域：重验原批准、有效执行、配置权限和门店范围。
package directory

import (
	"context"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	fact "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	check "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// arrivalInput 入口原文，逐项核对后转为已核请求，禁止直接透传。
type arrivalInput struct {
	Case    string // 原单原文
	Version string // 办理版本原文
	Source  string // 来源或亲验指向原文
	Day     string // 业务日原文
	Request string // 本次请求号
}

// arrivalRequest 本次入口已核的原单、办理版本、来源和业务日。
type arrivalRequest struct {
	Case    int64  // 入职原单
	Version int64  // 页面上的办理版本，回读为零
	Source  int64  // 受控来源依据
	Day     string // 严格业务日
	Request string // 本次请求号
}

// ArrivalWork 只保留锁内已核的原批准、有效执行和当前经办，禁止从请求补造。
type ArrivalWork struct {
	ticket *approvalTicket   // 当前修订及到岗授权
	exec   *entryExecution   // 已核指令与办理身份
	docket *ent.HcmPerDocket // 当前办理稿
}

// arrivalFact 本次命令已核准的事实类别、实际日、来源和亲验指向。
type arrivalFact struct {
	Command int64              // 本次受理命令
	Kind    string             // 实到、消息或亲验
	Actual  string             // 业务日
	Source  int64              // 受控来源依据
	Visit   *data.ArrivalVisit // 亲验指向的原报到
}

// ReportArrival 本店 HR 或门店按真实到店登记报到，同日跟进与原事实同事务提交。
func (w Workflow) ReportArrival(ctx context.Context, in *api.PersonnelArrivalReport) (*api.PersonnelArrivalReceipt, error) {
	q, err := (arrivalInput{Case: in.GetCaseId(), Version: in.GetExpectedVersion(), Source: in.GetSourceRef(),
		Day: in.GetActualDay(), Request: in.GetRequestId()}).target()
	if err != nil {
		return nil, err
	}
	var out *api.PersonnelArrivalReceipt
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: q.Case}, true, func(x *workSession) error {
		// 锁内重读原批准与执行，失败整笔回滚。
		v, err := x.arrivalTicket(q)
		if err != nil {
			return err
		}
		out, err = v.report(in, q)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// InspectArrival 亲验只由实际核对本人和证件原件的人签署，不能以接手代替。
func (w Workflow) InspectArrival(ctx context.Context, in *api.PersonnelArrivalInspect) (*api.PersonnelArrivalReceipt, error) {
	q, err := (arrivalInput{Case: in.GetCaseId(), Version: in.GetExpectedVersion(), Source: in.GetArrivalId(),
		Request: in.GetRequestId()}).targetID()
	if err != nil || !in.GetPersonSeen() || !in.GetOriginalSeen() || !in.GetMatch() {
		return nil, ErrInvalid
	}
	var out *api.PersonnelArrivalReceipt
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: q.Case}, true, func(x *workSession) error {
		// 亲验也先重验当前门店资格。
		v, err := x.arrivalTicket(q)
		if err != nil {
			return err
		}
		out, err = v.inspect(in, q)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RecordArrivalMessage 仅有消息先记来源待核，不产生实到、不改计划日、不占号额。
func (w Workflow) RecordArrivalMessage(ctx context.Context, in *api.PersonnelArrivalMessage) (*api.PersonnelArrivalReceipt, error) {
	q, err := (arrivalInput{Case: in.GetCaseId(), Version: in.GetExpectedVersion(), Source: in.GetSourceRef(),
		Day: in.GetReportedDay(), Request: in.GetRequestId()}).target()
	if err != nil {
		return nil, err
	}
	var out *api.PersonnelArrivalReceipt
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: q.Case}, true, func(x *workSession) error {
		// 消息来源同样只在锁内核准。
		v, err := x.arrivalTicket(q)
		if err != nil {
			return err
		}
		out, err = v.message(in, q)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ReadArrival 回读到岗待办上已登记的实到、消息和亲验事实。
func (w Workflow) ReadArrival(ctx context.Context, in *api.PersonnelArrivalDetailRequest) (*api.PersonnelArrivalDetailReply, error) {
	id, err := per.RecordID(in.GetCaseId())
	if err != nil || fmt.Sprint(id) != in.GetCaseId() {
		return nil, ErrInvalid
	}
	q := arrivalRequest{Case: id}
	var out *api.PersonnelArrivalDetailReply
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: id}, false, func(x *workSession) error {
		// 回读沿用同一到岗办理资格。
		v, err := x.arrivalTicket(q)
		if err != nil {
			return err
		}
		out, err = v.detail()
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// target 逐项核对原单、办理版本、受控来源、严格业务日和请求号。
func (a arrivalInput) target() (arrivalRequest, error) {
	q, err := a.targetID()
	if err == nil {
		err = q.withDay(a.Day)
	}
	if err != nil {
		return arrivalRequest{}, err
	}
	return q, nil
}

// targetID 只核对编号和请求号，业务日与亲验指向由原事实另行核对。
func (a arrivalInput) targetID() (arrivalRequest, error) {
	caseNo, err := per.RecordID(a.Case)
	ver, verr := per.RecordID(a.Version)
	src, serr := per.RecordID(a.Source)
	if err != nil || verr != nil || serr != nil || fmt.Sprint(caseNo) != a.Case || fmt.Sprint(ver) != a.Version || fmt.Sprint(src) != a.Source {
		return arrivalRequest{}, ErrInvalid
	}
	if !validKey(a.Request) {
		return arrivalRequest{}, ErrInvalid
	}
	return arrivalRequest{Case: caseNo, Version: ver, Source: src, Request: a.Request}, nil
}

// withDay 日期必须是当地真实业务日，不接受偏移时区或空值。
func (q *arrivalRequest) withDay(day string) error {
	if _, err := per.BusinessPeriod(day, day); err != nil {
		return ErrInvalid
	}
	q.Day = day
	return nil
}

// arrivalTicket 锁内重验原批准、有效执行、配置权限与门店范围，再由本人回避核验。
func (x *workSession) arrivalTicket(q arrivalRequest) (*ArrivalWork, error) {
	e, err := x.executionTicket(q.Case)
	if err != nil {
		return nil, err
	}
	d := e.owners.docket
	// 只处理尚未生效、只剩到岗一步的原单。
	if d.Stage != "ARRIVAL" || d.EmploymentID != nil || e.current.State != "READY" || e.current.TerminateCommandID != 0 {
		return nil, ErrConflict
	}
	// 到岗、查验和消息来源都要求当前配置的门店办理资格。
	if !e.entryOperator("DISPATCH") || e.partyRoot(e.me.Person) == e.partyRoot(d.SubjectKey) {
		return nil, ErrForbidden
	}
	return &ArrivalWork{ticket: e.approvalTicket, exec: e, docket: d}, nil
}

// report 首次实到与原日跟进同事务提交，重放只回查原事实。
func (v *ArrivalWork) report(in *api.PersonnelArrivalReport, q arrivalRequest) (*api.PersonnelArrivalReceipt, error) {
	req, gate := v.request("PER_ARRIVAL_REPORT", in.GetRequestId(), in.GetActualDay(), in.GetSourceRef(), in.GetExpectedVersion()), q.Version
	cmd, replay, err := v.accept(req, gate)
	if err != nil {
		return nil, err
	}
	row, err := v.append(arrivalFact{Command: commandID(cmd), Kind: "REPORT", Actual: q.Day, Source: q.Source})
	if err != nil {
		return nil, err
	}
	// 已有实到才按日跟进，重放不再领取新的交接。
	if !replay {
		err = v.arrived(cmd, row)
	}
	if err != nil {
		return nil, err
	}
	return v.receipt(row, "REPORTED"), nil
}

// inspect 亲验只追加事实，原报到和原批准内容不变。
func (v *ArrivalWork) inspect(in *api.PersonnelArrivalInspect, q arrivalRequest) (*api.PersonnelArrivalReceipt, error) {
	report, err := v.reported(q.Source)
	if err != nil {
		return nil, err
	}
	req, gate := v.request("PER_ARRIVAL_INSPECT", in.GetRequestId(), in.GetArrivalId(), in.GetExpectedVersion(), in.GetPersonSeen()), q.Version
	cmd, replay, err := v.accept(req, gate)
	if err != nil {
		return nil, err
	}
	row, err := v.append(v.visit(report, cmd))
	if err != nil {
		return nil, err
	}
	// 重放只回原事实，不再写审计。
	if !replay {
		err = v.trace(cmd, row)
	}
	if err != nil {
		return nil, err
	}
	return v.receipt(row, "INSPECTED"), nil
}

// message 仅有消息只留来源待核，不当作实到，也不生成跟进。
func (v *ArrivalWork) message(in *api.PersonnelArrivalMessage, q arrivalRequest) (*api.PersonnelArrivalReceipt, error) {
	req, gate := v.request("PER_ARRIVAL_MESSAGE", in.GetRequestId(), in.GetReportedDay(), in.GetSourceRef(), in.GetExpectedVersion()), q.Version
	cmd, replay, err := v.accept(req, gate)
	if err != nil {
		return nil, err
	}
	row, err := v.append(arrivalFact{Command: commandID(cmd), Kind: "MESSAGE", Actual: q.Day, Source: q.Source})
	if err != nil {
		return nil, err
	}
	// 重放只回原事实，不再写审计。
	if !replay {
		err = v.trace(cmd, row)
	}
	if err != nil {
		return nil, err
	}
	return v.receipt(row, "MESSAGE"), nil
}

// visit 亲验只指向本次原报到，签署时刻取服务器时间。
func (v *ArrivalWork) visit(report *ent.HcmPerArrival, cmd *ent.HcmCommand) arrivalFact {
	day := report.ActualDay.Format(time.DateOnly)
	return arrivalFact{Command: commandID(cmd), Kind: "INSPECT", Actual: day, Source: arrivalSource(report),
		Visit: &data.ArrivalVisit{ID: report.ID, Episode: report.EpisodeKey, Edition: report.FactNo, At: v.ticket.Now}}
}

// reported 亲验只能引用本修订内已保存的实到事实。
func (v *ArrivalWork) reported(id int64) (*ent.HcmPerArrival, error) {
	d := v.docket
	row, err := v.ticket.Tx.HcmPerArrival.Query().Where(fact.TenantID(d.TenantID), fact.BookID(d.BookID), fact.CaseID(d.CaseID),
		fact.RevisionID(d.RevisionID), fact.ID(id), fact.Kind("REPORT")).Only(v.ticket.ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, ErrConflict
	}
	return row, err
}

// request 摘要覆盖原单、修订、办理版本、业务日、来源和请求号，换义重放即拒绝。
func (v *ArrivalWork) request(action, request string, extra ...any) flow.Request {
	d := v.docket
	digest := orgDigest(append([]any{action, d.TenantID, d.BookID, d.CaseID, d.RevisionID, v.exec.current.Identity.InstructionKey}, extra...)...)
	return flow.Request{TenantID: uint32(d.TenantID), BookID: d.BookID, ActorKey: v.ticket.personnelActor(v.ticket.me.BindingID),
		ActionCode: action, ObjectKey: caseRef(d.CaseID), RequestKey: request, Digest: digest}
}

// accept 先查同请求回执；首受理才核对页面版本，重放不受后续版本影响。
func (v *ArrivalWork) accept(req flow.Request, version int64) (*ent.HcmCommand, bool, error) {
	old, err := v.ticket.prior(req)
	if err != nil || old != nil {
		return old, old != nil, err
	}
	// 版本只在首次受理时核对，同请求重放仍回原事实。
	if version > 0 && v.docket.Version != version {
		return nil, false, ErrConflict
	}
	cmd, err := v.ticket.workSession.record(req, req.ObjectKey, "COMPLETED")
	return cmd, false, err
}

// commandID 回查命中时只复用原命令号，不新建事实。
func commandID(c *ent.HcmCommand) int64 {
	if c == nil {
		return 0
	}
	return c.ID
}

// arrived 实到新事实与当日跟进的登记和审计同事务完成。
func (v *ArrivalWork) arrived(cmd *ent.HcmCommand, row *ent.HcmPerArrival) error {
	if err := v.followups(row, cmd.ID); err != nil {
		return err
	}
	return v.trace(cmd, row)
}

// append 交由报到仓储写入，事实类别和亲验指向均来自本次核准。
func (v *ArrivalWork) append(f arrivalFact) (*ent.HcmPerArrival, error) {
	row, err := data.AppendArrival(v.ticket.ctx, v.ticket.Tx, v.write(f))
	if err != nil {
		return nil, entryEditError(err)
	}
	return row, nil
}

// trace 新事实留一条命令审计，失败必须整笔回滚。
func (v *ArrivalWork) trace(cmd *ent.HcmCommand, row *ent.HcmPerArrival) error {
	_, err := v.ticket.log(cmd, caseRef(row.CaseID), workLog{After: row.FactNo, Receipt: row.Kind})
	return err
}

// write 组装仓储写入，人员、门店、依据和时区全部取自锁内核准结果。
func (v *ArrivalWork) write(f arrivalFact) data.ArrivalWrite {
	d, m := v.docket, v.ticket.me
	return data.ArrivalWrite{Session: v.ticket.Actor, Tenant: d.TenantID, Book: d.BookID, Company: d.CompanyKey, Store: d.OrgID,
		Subject: d.SubjectKey, Case: d.CaseID, Revision: d.RevisionID, Expected: d.Version, Member: int64(m.MembershipID),
		Binding: m.BindingID, Actor: m.Person, Command: f.Command, Source: f.Source, Basis: v.exec.current.Identity.InputDigest,
		Actual: f.Actual, Zone: v.ticket.team.Book.TimeZone, At: v.ticket.Now, Kind: f.Kind, Inspection: f.Visit, CheckView: v.view}
}

// view 回读历史事实时只核同一企业、账套和原单，范围已由查询限定。
func (v *ArrivalWork) view(_ context.Context, _ *ent.Tx, d *ent.HcmPerDocket) error {
	if d.TenantID != v.docket.TenantID || d.BookID != v.docket.BookID || d.CaseID != v.docket.CaseID {
		return ErrForbidden
	}
	return nil
}

// followups 实到当日的按日跟进与原事实同事务登记，失败整笔回滚。
func (v *ArrivalWork) followups(row *ent.HcmPerArrival, cmd int64) error {
	day := row.ActualDay.Format(time.DateOnly)
	period, err := per.BusinessPeriod(day, day)
	if err != nil {
		return ErrConflict
	}
	m, owner := v.ticket.me, data.FollowupOwner{}
	// 登记证据固定责任人当时的绑定和自然人，不能只记到岗操作人。
	if owner, err = followupDocketOwner(v.ticket.ctx, v.ticket.Tx, v.docket); err != nil {
		return err
	}
	q := data.FollowupRequest{Source: perstore.FollowupSource{TenantID: row.TenantID, Episode: row.EpisodeKey, Kind: "ATTENDANCE", Origin: row.ProofRef},
		BookID: row.BookID, CaseID: row.CaseID, RevisionID: row.RevisionID, Company: v.docket.CompanyKey, Subject: v.docket.SubjectKey,
		ArrivalID: row.ID, OwnerMember: int64(v.docket.OwnerMember), OwnerBinding: owner.Binding, OwnerKey: owner.Key,
		Period: period, Zone: v.ticket.team.Book.TimeZone,
		Proof: "arrival:" + fmt.Sprint(row.ID), Actor: data.FollowupActor{Member: int64(m.MembershipID), Binding: m.BindingID, Key: m.Person, Command: cmd}, At: v.ticket.Now}
	_, err = data.RegisterFollowups(v.ticket.ctx, v.ticket.Tx, q)
	return entryEditError(err)
}

// receipt 只回编号、类别、版本和业务日，不投影内部凭据。
func (v *ArrivalWork) receipt(row *ent.HcmPerArrival, state string) *api.PersonnelArrivalReceipt {
	day := ""
	if row.ActualDay != nil {
		day = row.ActualDay.Format(time.DateOnly)
	}
	return &api.PersonnelArrivalReceipt{ArrivalId: fmt.Sprint(row.ID), Edition: fmt.Sprint(row.FactNo), Kind: row.Kind, State: state, ActualDay: day}
}

// detail 按时间顺序回读已登记事实及最新查验尝试。
func (v *ArrivalWork) detail() (*api.PersonnelArrivalDetailReply, error) {
	d := v.docket
	rows, err := v.ticket.Tx.HcmPerArrival.Query().Where(fact.TenantID(d.TenantID), fact.BookID(d.BookID), fact.CaseID(d.CaseID),
		fact.RevisionID(d.RevisionID)).Order(ent.Asc(fact.FieldFactNo), ent.Asc(fact.FieldID)).All(v.ticket.ctx)
	if err != nil {
		return nil, err
	}
	out := &api.PersonnelArrivalDetailReply{CaseId: fmt.Sprint(d.CaseID)}
	for _, row := range rows {
		out.Facts = append(out.Facts, arrivalFactReply(row))
	}
	out.State, out.ActualDay = arrivalState(rows)
	out.CheckState = v.checkState()
	return out, nil
}

// arrivalFactReply 单条事实只投影类别、版本和业务日。
func arrivalFactReply(row *ent.HcmPerArrival) *api.PersonnelArrivalFact {
	day := ""
	if row.ActualDay != nil {
		day = row.ActualDay.Format(time.DateOnly)
	}
	// 只有亲验行标记已核本人和原件。
	return &api.PersonnelArrivalFact{Id: fmt.Sprint(row.ID), Kind: row.Kind, Edition: fmt.Sprint(row.FactNo), ActualDay: day, Inspected: row.Kind == "INSPECT"}
}

// arrivalState 以最后一条实到定当前状况，消息不覆盖已保存的实到。
func arrivalState(rows []*ent.HcmPerArrival) (string, string) {
	state, day := "NONE", ""
	for _, row := range rows {
		if row.ActualDay == nil {
			continue
		}
		// 实到、消息和亲验按事实顺序推进，旧消息不改变后续结论。
		switch row.Kind {
		case "REPORT":
			state, day = "REPORTED", row.ActualDay.Format(time.DateOnly)
		case "MESSAGE":
			if state == "NONE" {
				state = "MESSAGE"
			}
		case "INSPECT":
			if state == "REPORTED" {
				state = "INSPECTED"
			}
		}
	}
	return state, day
}

// checkState 只回查最新一次查验尝试的结论，未发起时为空。
func (v *ArrivalWork) checkState() string {
	d := v.docket
	row, err := v.ticket.Tx.HcmPerArrivalCheck.Query().Where(check.TenantID(d.TenantID), check.BookID(d.BookID),
		check.CaseID(d.CaseID), check.RevisionID(d.RevisionID)).Order(ent.Desc(check.FieldID)).First(v.ticket.ctx)
	if err != nil {
		return ""
	}
	return row.State
}

// arrivalSource 复用原报到的受控来源编号，亲验不得另造出处。
func arrivalSource(row *ent.HcmPerArrival) int64 {
	id, err := per.RecordID(row.ProofRef)
	if err != nil {
		return 0
	}
	return id
}
