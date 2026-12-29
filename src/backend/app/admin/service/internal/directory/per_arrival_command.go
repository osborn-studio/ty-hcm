// 报到、亲验与消息待核共用一个锁内受理域：重验原批准、有效执行、配置权限和门店范围。
package directory

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	fact "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	check "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	evidence "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	instruction "go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// arrivalInput 入口原文，逐项核对后转为已核请求，禁止直接透传。
type arrivalInput struct {
	Case    string // 原单原文
	Version string // 办理版本原文
	Source  string // 亲验或核实指向的原事实编号原文
	Day     string // 业务日原文
	Request string // 本次请求号
}

// arrivalRequest 本次入口已核的原单、办理版本、来源、业务日和说明。
type arrivalRequest struct {
	Case    int64  // 入职原单
	Version int64  // 页面上的办理版本，回读为零
	Source  int64  // 亲验、核实或异议指向的原事实编号
	Day     string // 严格业务日
	Note    string // 页面传来的门店记录编号文字说明
	Request string // 本次请求号
}

// ArrivalWork 只保留锁内已核的原批准、有效执行和当前经办，禁止从请求补造。
type ArrivalWork struct {
	ticket *approvalTicket   // 当前修订及到岗授权
	exec   *entryExecution   // 已核指令与办理身份
	docket *ent.HcmPerDocket // 当前办理稿
}

// arrivalFact 本次命令已核准的事实类别、实际日、来源、指向和依据。
type arrivalFact struct {
	Command   int64              // 本次受理命令
	Kind      string             // 实到、消息、亲验、核实或失效
	Actual    string             // 业务日；消息、核实和失效为空
	Reported  string             // 消息所指业务日
	Source    int64              // 旧式来源编号
	Proof     string             // 服务端受控引用
	Prior     int64              // 指向原消息或原事实
	Episode   string             // 原事实报到键
	ReasonRef int64              // 受控说明引用
	Basis     string             // 本事实核准依据摘要
	Visit     *data.ArrivalVisit // 亲验指向的原报到
}

// arrivalIssueInput 登记本人异议或查验对不上的已核请求、类别和原因。
type arrivalIssueInput struct {
	Q      arrivalRequest // 已核原单、版本和请求号
	Kind   string         // OBJECTION 或 MISMATCH
	Reason string         // 哪里不对或异议说明
}

// ReportArrival 本店 HR 或门店按真实到店登记报到，同日跟进与原事实同事务提交。
func (w Workflow) ReportArrival(ctx context.Context, in *api.PersonnelArrivalReport) (*api.PersonnelArrivalReceipt, error) {
	q, err := arrivalTextInput(in.GetCaseId(), in.GetExpectedVersion(), in.GetRequestId(), in.GetSourceRef())
	if err == nil {
		err = q.withDay(in.GetActualDay())
	}
	if err != nil {
		return nil, err
	}
	var out *api.PersonnelArrivalReceipt
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: q.Case}, true, func(x *workSession) error {
		// 锁内重读原批准与执行，先按当前身份重验权限再查原受理。
		v, err := x.arrivalBaseTicket(q)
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

// InspectArrival 现场亲验：见到本人和原件且对得上写亲验，未见或对不上须写明原因并登记独立异议事实。
func (w Workflow) InspectArrival(ctx context.Context, in *api.PersonnelArrivalInspect) (*api.PersonnelArrivalReceipt, error) {
	q, err := (arrivalInput{Case: in.GetCaseId(), Version: in.GetExpectedVersion(), Source: in.GetArrivalId(),
		Request: in.GetRequestId()}).targetID()
	if err != nil {
		return nil, ErrInvalid
	}
	// 见到本人和原件且对得上才沿用原亲验入口。
	if in.GetPersonSeen() && in.GetOriginalSeen() && in.GetMatch() {
		return w.inspectMatched(ctx, in, q)
	}
	// 未见本人、未见原件或对不上都必须写明哪里不对。
	reason, ok := per.ProfileText(in.GetReason(), 500)
	if !ok {
		return nil, ErrInvalid
	}
	// 对不上追加独立异议事实，不改写原亲验或报到。
	return w.arrivalMismatch(ctx, in, q, reason)
}

// inspectMatched 对得上的现场亲验只追加 INSPECT 事实。
func (w Workflow) inspectMatched(ctx context.Context, in *api.PersonnelArrivalInspect, q arrivalRequest) (*api.PersonnelArrivalReceipt, error) {
	var out *api.PersonnelArrivalReceipt
	err := w.runPERScope(ctx, &data.PERApprovalScope{Case: q.Case}, true, func(x *workSession) error {
		// 亲验先重验当前门店资格，再由受理方法区分重放与新请求。
		v, err := x.arrivalBaseTicket(q)
		if err != nil {
			return err
		}
		out, err = v.inspect(in, q)
		return err
	})
	return out, err
}

// arrivalMismatch 查验对不上须已保存报到事实，追加 MISMATCH 并通知经办。
func (w Workflow) arrivalMismatch(ctx context.Context, in *api.PersonnelArrivalInspect, q arrivalRequest, reason string) (*api.PersonnelArrivalReceipt, error) {
	var out *api.PersonnelArrivalReceipt
	err := w.runPERScope(ctx, &data.PERApprovalScope{Case: q.Case}, true, func(x *workSession) error {
		// 对不上由当前到岗办理人登记，重放仍先核当前权限。
		v, err := x.arrivalBaseTicket(q)
		if err != nil {
			return err
		}
		out, err = v.mismatch(in, q, reason)
		return err
	})
	return out, err
}

// RecordArrivalObjection 登记本人异议或查验对不上，单据仍待到岗并通知经办。
func (w Workflow) RecordArrivalObjection(ctx context.Context, in *api.PersonnelArrivalObjection) (*api.PersonnelArrivalReceipt, error) {
	issue, err := arrivalObjectionInput(in)
	if err != nil {
		return nil, err
	}
	var out *api.PersonnelArrivalReceipt
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: issue.Q.Case}, true, func(x *workSession) error {
		// 异议先重验当前身份与核实或到岗办理权。
		v, err := x.arrivalVerifyBase(issue.Q)
		if err != nil {
			return err
		}
		out, err = v.objection(in, issue)
		return err
	})
	return out, err
}

// RecordArrivalMessage 仅有消息先记来源待核，不产生实到、不改计划日、不占号额。
func (w Workflow) RecordArrivalMessage(ctx context.Context, in *api.PersonnelArrivalMessage) (*api.PersonnelArrivalReceipt, error) {
	q, err := arrivalTextInput(in.GetCaseId(), in.GetExpectedVersion(), in.GetRequestId(), in.GetSourceRef())
	if err == nil {
		err = q.withDay(in.GetReportedDay())
	}
	if err != nil {
		return nil, err
	}
	var out *api.PersonnelArrivalReceipt
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: q.Case}, true, func(x *workSession) error {
		// 消息来源同样只在锁内核准，先重验权限再查原受理。
		v, err := x.arrivalBaseTicket(q)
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

// VerifyArrival 核实或失效只追加指向原消息的事实，不改写原消息行。
func (w Workflow) VerifyArrival(ctx context.Context, in *api.PersonnelArrivalVerify) (*api.PersonnelArrivalReceipt, error) {
	q, reason, err := arrivalVerifyInput(in)
	if err != nil {
		return nil, err
	}
	var out *api.PersonnelArrivalReceipt
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: q.Case}, true, func(x *workSession) error {
		// 核实同样先在本单锁内重验身份与权限，再由调用区分重放与新请求。
		v, err := x.arrivalVerifyBase(q)
		if err != nil {
			return err
		}
		out, err = v.verify(in, q, reason)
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
	if err != nil || fmt.Sprint(id) != in.GetCaseId() || in.GetResultOnly() != (in.GetRequestId() != "") {
		return nil, ErrInvalid
	}
	var out *api.PersonnelArrivalDetailReply
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: id}, false, func(x *workSession) error {
		if in.GetResultOnly() {
			out, err = x.arrivalResult(id, in.GetRequestId())
			return err
		}
		// 受阻后按核实或处置权回读，其余沿用原到岗读取门。
		v, err := x.arrivalReadTicket(arrivalRequest{Case: id})
		if err != nil {
			return err
		}
		out, err = v.detail()
		return err
	})
	return out, err
}

// arrivalVerifyInput 逐项核对核实入口的单据、原消息、结果、依据和请求号。
func arrivalVerifyInput(in *api.PersonnelArrivalVerify) (arrivalRequest, string, error) {
	if in.GetResult() != "VERIFY" && in.GetResult() != "INVALID" {
		return arrivalRequest{}, "", ErrInvalid
	}
	reason, ok := per.ProfileText(in.GetReason(), 500)
	if !ok {
		return arrivalRequest{}, "", ErrInvalid
	}
	q, err := (arrivalInput{Case: in.GetCaseId(), Version: in.GetExpectedVersion(), Source: in.GetArrivalId(),
		Request: in.GetRequestId()}).targetID()
	if err != nil {
		return arrivalRequest{}, "", err
	}
	return q, reason, nil
}

// arrivalObjectionInput 核对异议入口的原单、版本、类别、说明和请求号。
func arrivalObjectionInput(in *api.PersonnelArrivalObjection) (arrivalIssueInput, error) {
	caseNo, err := per.RecordID(in.GetCaseId())
	ver, verr := per.RecordID(in.GetExpectedVersion())
	// 编号必须规范且与原文一致。
	if err != nil || verr != nil || fmt.Sprint(caseNo) != in.GetCaseId() || fmt.Sprint(ver) != in.GetExpectedVersion() || !validKey(in.GetRequestId()) {
		return arrivalIssueInput{}, ErrInvalid
	}
	// 只接受本人异议或查验对不上两类。
	kind := in.GetKind()
	if kind != "OBJECTION" && kind != "MISMATCH" {
		return arrivalIssueInput{}, ErrInvalid
	}
	// 说明必填并按现有资料文本规则限制长度。
	reason, ok := per.ProfileText(in.GetReason(), 500)
	if !ok {
		return arrivalIssueInput{}, ErrInvalid
	}
	return arrivalIssueInput{Q: arrivalRequest{Case: caseNo, Version: ver, Request: in.GetRequestId()}, Kind: kind, Reason: reason}, nil
}

// arrivalTextInput 核对原单、版本、请求号及门店记录编号文字说明，页面文本不当证据。
func arrivalTextInput(caseID, version, request, note string) (arrivalRequest, error) {
	caseNo, err := per.RecordID(caseID)
	ver, verr := per.RecordID(version)
	// 原单与版本仍须规范十进制编号。
	if err != nil || verr != nil || fmt.Sprint(caseNo) != caseID || fmt.Sprint(ver) != version || !validKey(request) {
		return arrivalRequest{}, ErrInvalid
	}
	// 页面来源只作文字说明，按普通受控文本长度校验。
	text, ok := per.ProfileText(note, 500)
	if !ok {
		return arrivalRequest{}, ErrInvalid
	}
	return arrivalRequest{Case: caseNo, Version: ver, Note: text, Request: request}, nil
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

// arrivalReadTicket 受阻后允许核实经办或独立处置人回读，其他状态沿用原到岗读取规则。
func (x *workSession) arrivalReadTicket(q arrivalRequest) (*ArrivalWork, error) {
	v, err := x.arrivalBase(q.Case)
	if err != nil {
		return nil, err
	}
	d, e := v.docket, v.exec
	// 本人回避始终生效。
	if e.partyRoot(e.me.Person) == e.partyRoot(d.SubjectKey) {
		return nil, ErrForbidden
	}
	// 受阻后仅核实经办或独立处置权人可读，普通到岗确认人仍关闭。
	if v.blockedReadable() {
		return v.blockedRead(e)
	}
	// 非受阻状态沿用原到岗办理资格与开放校验。
	if !e.entryOperator("DISPATCH") {
		return v.handlerFollowup()
	}
	if err = v.open(); err != nil {
		return nil, err
	}
	return v, nil
}

// blockedRead 按现有权限判定受阻回读：核实经办或处置人放行，普通确认人保持关闭。
func (v *ArrivalWork) blockedRead(e *entryExecution) (*ArrivalWork, error) {
	// 当前仍具核实经办权或独立处置权即可读取。
	if e.entryHandler() || e.arrivalDisposeAllowed() {
		return v, nil
	}
	// 无到岗资格仍拒绝，仅有到岗资格按原关窗规则冲突。
	if !e.entryOperator("DISPATCH") {
		return nil, ErrForbidden
	}
	return nil, ErrConflict
}

// blockedReadable 只判定执行受阻且原单仍在到岗步骤。
func (v *ArrivalWork) blockedReadable() bool {
	d, e := v.docket, v.exec
	// 已入职或非到岗步骤不得按受阻读取。
	if d.EmploymentID != nil || !data.ArrivalWindow(d.Stage, "VERIFY") && d.Stage != "ARRIVAL_LOCKED" {
		return false
	}
	return e.current.State == "BLOCKED"
}

// arrivalBaseTicket 先按当前身份重验到岗办理权和本人回避，不先判单据是否开放。
func (x *workSession) arrivalBaseTicket(q arrivalRequest) (*ArrivalWork, error) {
	v, err := x.arrivalBase(q.Case)
	if err != nil {
		return nil, err
	}
	d, e := v.docket, v.exec
	// 先核本人回避和当前到岗办理权，重放也须按当前身份重新通过。
	if e.partyRoot(e.me.Person) == e.partyRoot(d.SubjectKey) || !e.entryOperator("DISPATCH") {
		return nil, ErrForbidden
	}
	return v, nil
}

// arrivalBase 只装载当前批准、有效执行和办理稿，具体动作另核状态与权限。
func (x *workSession) arrivalBase(caseID int64) (*ArrivalWork, error) {
	e, err := x.executionTicket(caseID)
	if err != nil {
		return nil, err
	}
	return &ArrivalWork{ticket: e.approvalTicket, exec: e, docket: e.owners.docket}, nil
}

// open 只处理尚未生效、只剩到岗一步且当前有到岗办理权的原单。
func (v *ArrivalWork) open() error { return v.openFact("") }

// openFact 在审计划只接受事实登记，亲验必须先结束原申请。
func (v *ArrivalWork) openFact(kind string) error {
	d, e := v.docket, v.exec
	if !data.ArrivalWindow(d.Stage, kind) || d.EmploymentID != nil || e.current.TerminateCommandID != 0 {
		return ErrConflict
	}
	if !e.entryOperator("DISPATCH") || e.partyRoot(e.me.Person) == e.partyRoot(d.SubjectKey) {
		return ErrForbidden
	}
	// 受阻时仅为已核实本人来过的消息开放补报。
	return v.checkFactState(kind)
}

// arrivalVerifyBase 先按当前身份重验核实或处置权，不先判单据是否开放。
func (x *workSession) arrivalVerifyBase(q arrivalRequest) (*ArrivalWork, error) {
	v, err := x.arrivalBase(q.Case)
	if err != nil {
		return nil, err
	}
	d, e := v.docket, v.exec
	// 本人回避始终生效，核实权可由到岗办理人、经办 HR 或独立处置人持有。
	if e.partyRoot(e.me.Person) == e.partyRoot(d.SubjectKey) {
		return nil, ErrForbidden
	}
	if !e.entryOperator("DISPATCH") && !e.entryHandler() && !e.arrivalDisposeAllowed() {
		return nil, ErrForbidden
	}
	return v, nil
}

// verifyOpen 新核实请求只允许在待到岗或受阻时追加，重放由原受理回执处理。
func (v *ArrivalWork) verifyOpen() error {
	d, e := v.docket, v.exec
	if !data.ArrivalWindow(d.Stage, "VERIFY") || d.EmploymentID != nil {
		return ErrConflict
	}
	// 待到岗由到岗办理人或经办 HR 核实。
	if e.current.State == "READY" && e.current.TerminateCommandID == 0 && (e.entryOperator("DISPATCH") || e.entryHandler()) {
		return nil
	}
	// 受阻后由仍有权核实的经办或独立处置人补充核实。
	if e.current.State == "BLOCKED" && e.arrivalResolveAllowed() {
		return nil
	}
	return ErrConflict
}

// entryHandler 当前仍获准办理入职的经办 HR 才可核实或读取受阻依据。
func (t *entryExecution) entryHandler() bool {
	return t.permit(t.me, "entry", "submit", "DRAFT")
}

// arrivalDisposeAllowed 独立处置人按其当前终态节点核验终止许可。
func (t *entryExecution) arrivalDisposeAllowed() bool {
	return t.independentHandler(workActor(t.me)) && t.permit(t.me, "terminate", "execute", t.registeredState("TERMINATE"))
}

// arrivalResolveAllowed 受阻后仅核实经办或独立处置人可继续核实。
func (t *entryExecution) arrivalResolveAllowed() bool {
	return t.entryHandler() || t.arrivalDisposeAllowed()
}

// report 首次实到与原日跟进同事务提交，重放先按原请求回查原事实。
func (v *ArrivalWork) report(in *api.PersonnelArrivalReport, q arrivalRequest) (*api.PersonnelArrivalReceipt, error) {
	req := v.request("PER_ARRIVAL_REPORT", in.GetRequestId(), in.GetActualDay(), in.GetSourceRef(), in.GetExpectedVersion())
	// 同请求重放不检查已推进版本或关窗状态。
	if out, ok, err := v.replayed(req, "REPORT"); err != nil || ok {
		return out, err
	}
	// 在审期间保留真实报到，但不能视作亲验。
	if err := v.openFact("REPORT"); err != nil {
		return nil, err
	}
	// 新请求才核对页面版本并写入实到与原日跟进。
	return v.newReport(req, q)
}

// newReport 新写首次实到并同事务登记按日跟进。
func (v *ArrivalWork) newReport(req flow.Request, q arrivalRequest) (*api.PersonnelArrivalReceipt, error) {
	cmd, replay, err := v.accept(req, q.Version)
	if err != nil {
		return nil, err
	}
	row, err := v.append(arrivalFact{Command: commandID(cmd), Kind: "REPORT", Actual: q.Day, Proof: v.proofRef("REPORT", "", cmd)})
	if err != nil {
		return nil, err
	}
	// 已有实到才按日跟进，重放不再领取新的交接。
	if !replay {
		err = v.arrived(cmd, row, q.Note)
	}
	if err != nil {
		return nil, err
	}
	return v.receipt(row, "REPORTED"), nil
}

// inspect 亲验只追加事实，重放先按原请求回查原事实，新请求才核报到与开放状态。
func (v *ArrivalWork) inspect(in *api.PersonnelArrivalInspect, q arrivalRequest) (*api.PersonnelArrivalReceipt, error) {
	req := v.request("PER_ARRIVAL_INSPECT", in.GetRequestId(), in.GetArrivalId(), in.GetExpectedVersion(), in.GetPersonSeen())
	// 同请求重放不检查已推进版本或关窗状态。
	if out, ok, err := v.replayed(req, "INSPECT"); err != nil || ok {
		return out, err
	}
	// 新请求才检查单据是否仍开放并核对原报到。
	if err := v.open(); err != nil && !v.supplementVisit() {
		return nil, err
	}
	// 新请求才追加亲验事实。
	return v.newInspect(req, q)
}

// newInspect 新写亲验并沿用原报到，重放只回原事实。
func (v *ArrivalWork) newInspect(req flow.Request, q arrivalRequest) (*api.PersonnelArrivalReceipt, error) {
	report, err := v.reported(q.Source)
	if err != nil {
		return nil, err
	}
	cmd, replay, err := v.accept(req, q.Version)
	if err != nil {
		return nil, err
	}
	return v.saveInspection(report, cmd, replay)
}

// saveInspection 重放只回原事实，不重记审核或查验受阻。
func (v *ArrivalWork) saveInspection(report *ent.HcmPerArrival, cmd *ent.HcmCommand, replay bool) (*api.PersonnelArrivalReceipt, error) {
	if err := v.replaceLostVisit(report, cmd); err != nil {
		return nil, err
	}
	row, err := v.append(v.visit(report, cmd))
	if err != nil {
		return nil, err
	}
	// 亲验当次若发生锁定，依据必须与事实一起提交。
	if !replay {
		if err = v.inspectDateLock(row, cmd); err != nil {
			return nil, err
		}
		err = v.trace(cmd, row, "")
	}
	if err != nil {
		return nil, err
	}
	return v.inspectionReply(row)
}

// message 每条消息只记来源待核和消息所指日，重放先查原受理，新请求才判开放。
func (v *ArrivalWork) message(in *api.PersonnelArrivalMessage, q arrivalRequest) (*api.PersonnelArrivalReceipt, error) {
	req := v.request("PER_ARRIVAL_MESSAGE", in.GetRequestId(), in.GetReportedDay(), in.GetSourceRef(), in.GetExpectedVersion())
	// 同请求重放先查原受理，不再检查版本或关窗状态。
	if out, ok, err := v.replayed(req, "MESSAGE"); err != nil || ok {
		return out, err
	}
	// 新请求才检查单据是否仍开放。
	if err := v.open(); err != nil {
		return nil, err
	}
	// 新请求才写入消息待核事实。
	return v.newMessage(req, q)
}

// newMessage 新写一条消息待核事实，不写实际到岗日。
func (v *ArrivalWork) newMessage(req flow.Request, q arrivalRequest) (*api.PersonnelArrivalReceipt, error) {
	cmd, replay, err := v.accept(req, q.Version)
	if err != nil {
		return nil, err
	}
	// 每条消息独立留证，受控引用带消息所指业务日而不写实际到岗日。
	fact := arrivalFact{Command: commandID(cmd), Kind: "MESSAGE", Reported: q.Day,
		Proof: v.proofRef("MESSAGE", q.Day, cmd), Source: 0}
	row, err := v.append(fact)
	if err != nil {
		return nil, err
	}
	// 重放只回原事实，不再重复记审计。
	if !replay {
		err = v.trace(cmd, row, q.Note)
	}
	if err != nil {
		return nil, err
	}
	return v.receipt(row, "MESSAGE"), nil
}

// mismatch 查验对不上先按请求号查重放，新请求才核对报到和单据开放状态。
func (v *ArrivalWork) mismatch(in *api.PersonnelArrivalInspect, q arrivalRequest, reason string) (*api.PersonnelArrivalReceipt, error) {
	// 摘要覆盖本人、原件和是否对上，换观察结果的重放按同键异义拒绝。
	req := v.request("PER_ARRIVAL_MISMATCH", in.GetRequestId(), in.GetArrivalId(), in.GetExpectedVersion(),
		in.GetPersonSeen(), in.GetOriginalSeen(), in.GetMatch(), reason)
	// 同请求重放只回原异议事实，不重复通知或改写原报到。
	if out, ok, err := v.replayed(req, "MISMATCH"); err != nil || ok {
		return out, err
	}
	// 新请求才核对单据是否开放及原报到是否存在。
	if err := v.issueOpen("MISMATCH"); err != nil {
		return nil, err
	}
	if _, err := v.reported(q.Source); err != nil {
		return nil, err
	}
	return v.newIssue(req, arrivalIssueInput{Q: q, Kind: "MISMATCH", Reason: reason})
}

// objection 登记本人异议，重放先回原事实，新请求才检查单据开放状态。
func (v *ArrivalWork) objection(in *api.PersonnelArrivalObjection, issue arrivalIssueInput) (*api.PersonnelArrivalReceipt, error) {
	req := v.request("PER_ARRIVAL_OBJECTION", in.GetRequestId(), issue.Kind, issue.Reason, in.GetExpectedVersion())
	// 同请求重放只回原异议事实，不重复通知或新增行。
	if out, ok, err := v.replayed(req, issue.Kind); err != nil || ok {
		return out, err
	}
	// 新请求才检查单据是否仍开放。
	if err := v.issueOpen(issue.Kind); err != nil {
		return nil, err
	}
	return v.newIssue(req, issue)
}

// issueOpen 异议只允许待办理入职单在待到岗或受阻时登记，不重新开放终态。
func (v *ArrivalWork) issueOpen(kind string) error {
	d, e := v.docket, v.exec
	// 原单仍须处于到岗步骤且尚未生效。
	if !data.ArrivalWindow(d.Stage, kind) || d.EmploymentID != nil {
		return ErrConflict
	}
	// 待到岗或执行受阻均可登记到场情况。
	if e.current.State == "READY" || e.current.State == "BLOCKED" {
		return nil
	}
	return ErrConflict
}

// newIssue 新写异议命令、受控说明和通知经办同事务完成。
func (v *ArrivalWork) newIssue(req flow.Request, issue arrivalIssueInput) (*api.PersonnelArrivalReceipt, error) {
	cmd, _, err := v.accept(req, issue.Q.Version)
	if err != nil {
		return nil, err
	}
	return v.resolveIssue(cmd, issue.Kind, issue.Reason)
}

// resolveIssue 密封异议原因、追加独立事实并通知经办核实。
func (v *ArrivalWork) resolveIssue(cmd *ent.HcmCommand, kind, reason string) (*api.PersonnelArrivalReceipt, error) {
	reasonRef, err := perstore.RecordReason(v.ticket.ctx, v.ticket.Tx, cmd, reason)
	if err != nil {
		return nil, entryEditError(err)
	}
	basis := orgDigest("PER_ARRIVAL_ISSUE", kind, reason)
	fact := arrivalFact{Command: commandID(cmd), Kind: kind, Proof: v.proofRef(kind, "", cmd), ReasonRef: reasonRef, Basis: basis}
	row, err := v.append(fact)
	if err != nil {
		return nil, err
	}
	// 新异议留审计并发送系统内待办提醒，失败整笔回滚。
	if err = v.trace(cmd, row, ""); err != nil {
		return nil, err
	}
	if err = v.notifyIssue(cmd); err != nil {
		return nil, err
	}
	return v.receipt(row, kind), nil
}

// notifyIssue 复用系统内提醒的事件写法通知当前经办，不走对外发送。
func (v *ArrivalWork) notifyIssue(cmd *ent.HcmCommand) error {
	d := v.docket
	// 当前经办成员和绑定组成接收提示键，不写原因或个人资料。
	key := v.noticeKey()
	_, err := v.ticket.Tx.HcmEvent.Create().SetTenantID(cmd.TenantID).SetBookID(d.BookID).
		SetCommandID(cmd.ID).SetTraceID(cmd.TraceID).SetEventCode("PER_ARRIVAL_NOTICE").SetActorKey(cmd.ActorKey).
		SetObjectKey(key).SetOutcome("COMPLETED").SetDetails([]byte("{}")).Save(v.ticket.ctx)
	return err
}

// arrivalVerifyWork 核实/失效已核请求、原消息和原因。
type arrivalVerifyWork struct {
	Req    flow.Request
	In     *api.PersonnelArrivalVerify
	Q      arrivalRequest
	Reason string
}

// verify 核实或失效追加一行并指向原消息，记录核实人、时间、结果、依据和受控原因。
func (v *ArrivalWork) verify(in *api.PersonnelArrivalVerify, q arrivalRequest, reason string) (*api.PersonnelArrivalReceipt, error) {
	req := v.request("PER_ARRIVAL_VERIFY", in.GetRequestId(), in.GetArrivalId(), in.GetExpectedVersion(), in.GetResult(), reason)
	// 同请求重放先按原受理回执返回，不重新密封或追加。
	if out, ok, err := v.replayed(req, in.GetResult()); err != nil || ok {
		return out, err
	}
	// 新请求才检查单据是否仍开放。
	if err := v.verifyOpen(); err != nil {
		return nil, err
	}
	return v.verifyNew(arrivalVerifyWork{Req: req, In: in, Q: q, Reason: reason})
}

// verifyNew 新请求核对原事实后追加核实或失效结论。
func (v *ArrivalWork) verifyNew(w arrivalVerifyWork) (*api.PersonnelArrivalReceipt, error) {
	msg, err := v.factByID(w.Q.Source)
	if err != nil {
		return nil, err
	}
	cmd, _, err := v.accept(w.Req, w.Q.Version)
	if err != nil {
		return nil, err
	}
	// 消息还要核对未被正式报到亲验覆盖；异议由仓储防重复处置。
	if msg.Kind == "MESSAGE" {
		if err = v.checkMessagePending(msg); err != nil {
			return nil, err
		}
	}
	return v.resolveMessage(cmd, msg, w.In.GetResult(), w.Reason)
}

// resolveMessage 新写核实或失效事实，原因和依据同命令密封保存。
func (v *ArrivalWork) resolveMessage(cmd *ent.HcmCommand, msg *ent.HcmPerArrival, result, reason string) (*api.PersonnelArrivalReceipt, error) {
	// 核实依据原文按现有处置说明密封，不进入事件或错误。
	reasonRef, err := perstore.RecordReason(v.ticket.ctx, v.ticket.Tx, cmd, reason)
	if err != nil {
		return nil, entryEditError(err)
	}
	// 依据摘要绑定原消息、结果和说明，便于独立复核。
	basis := orgDigest("PER_ARRIVAL_VERIFY", msg.ID, msg.EpisodeKey, result, reason)
	fact := arrivalFact{Command: commandID(cmd), Kind: result, Proof: v.proofRef(result, "", cmd), Prior: msg.ID,
		Episode: msg.EpisodeKey, ReasonRef: reasonRef, Basis: basis}
	row, err := v.append(fact)
	if err != nil {
		return nil, err
	}
	// 新事实留一条命令审计，失败整笔回滚。
	if err = v.trace(cmd, row, ""); err != nil {
		return nil, err
	}
	return v.receipt(row, result), nil
}

// factByID 核实或失效只引用当前修订内已保存的消息、对不上或本人异议。
func (v *ArrivalWork) factByID(id int64) (*ent.HcmPerArrival, error) {
	d := v.docket
	row, err := v.ticket.Tx.HcmPerArrival.Query().Where(fact.TenantID(d.TenantID), fact.BookID(d.BookID), fact.CaseID(d.CaseID),
		fact.RevisionID(d.RevisionID), fact.ID(id), fact.KindIn("MESSAGE", "OBJECTION", "MISMATCH")).Only(v.ticket.ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, ErrConflict
	}
	return row, err
}

// checkMessagePending 已由正式报到亲验或已有核实结果的消息不再重复处置。
func (v *ArrivalWork) checkMessagePending(msg *ent.HcmPerArrival) error {
	d := v.docket
	rows, err := v.ticket.Tx.HcmPerArrival.Query().Where(fact.TenantID(d.TenantID), fact.BookID(d.BookID), fact.CaseID(d.CaseID),
		fact.RevisionID(d.RevisionID)).All(v.ticket.ctx)
	if err != nil {
		return err
	}
	// 与确认和终止共用同一条消息的覆盖判断。
	if perstore.ArrivalMessageState(rows, msg) != "" {
		return ErrConflict
	}
	return nil
}

// replayed 先查同身份同请求号的旧回执，只有没有旧受理才继续判新请求。
func (v *ArrivalWork) replayed(req flow.Request, kind string) (*api.PersonnelArrivalReceipt, bool, error) {
	old, err := v.ticket.prior(req)
	if err != nil || old == nil {
		return nil, false, err
	}
	out, err := v.replayFact(old, kind)
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

// replayFact 同请求重放只回原事实，不再密封新原因或新增行。
func (v *ArrivalWork) replayFact(cmd *ent.HcmCommand, kind string) (*api.PersonnelArrivalReceipt, error) {
	d := v.docket
	row, err := v.ticket.Tx.HcmPerArrival.Query().Where(fact.TenantID(d.TenantID), fact.BookID(d.BookID), fact.CaseID(d.CaseID),
		fact.CommandID(cmd.ID), fact.Kind(kind)).Only(v.ticket.ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	// 重放回执状态与原受理一致，不沿用当前单据状态。
	state := kind
	switch kind {
	case "REPORT":
		state = "REPORTED"
	case "INSPECT":
		return v.inspectionReply(row)
	}
	return v.receipt(row, state), nil
}

// visit 亲验只指向本次原报到，签署时刻取服务器时间。
func (v *ArrivalWork) visit(report *ent.HcmPerArrival, cmd *ent.HcmCommand) arrivalFact {
	day := report.ActualDay.Format(time.DateOnly)
	return arrivalFact{Command: commandID(cmd), Kind: "INSPECT", Actual: day, Proof: v.proofRef("INSPECT", "", cmd),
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
func (v *ArrivalWork) arrived(cmd *ent.HcmCommand, row *ent.HcmPerArrival, note string) error {
	if err := v.followups(row, cmd.ID); err != nil {
		return err
	}
	return v.trace(cmd, row, note)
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
func (v *ArrivalWork) trace(cmd *ent.HcmCommand, row *ent.HcmPerArrival, note string) error {
	_, err := v.ticket.log(cmd, caseRef(row.CaseID), workLog{After: row.FactNo, Receipt: row.Kind, StoreRecord: note})
	return err
}

// write 组装仓储写入，人员、门店、依据和时区全部取自锁内核准结果。
func (v *ArrivalWork) write(f arrivalFact) data.ArrivalWrite {
	d, m := v.docket, v.ticket.me
	basis := f.Basis
	if basis == "" {
		basis = v.exec.current.Identity.InputDigest
	}
	return data.ArrivalWrite{Session: v.ticket.Actor, Tenant: d.TenantID, Book: d.BookID, Company: d.CompanyKey, Store: d.OrgID,
		Subject: d.SubjectKey, Case: d.CaseID, Revision: d.RevisionID, Expected: d.Version, Member: int64(m.MembershipID),
		Binding: m.BindingID, Actor: m.Person, Command: f.Command, Source: f.Source, Proof: f.Proof, Basis: basis,
		Actual: f.Actual, Reported: f.Reported, Zone: v.ticket.team.Book.TimeZone, At: v.ticket.Now, Kind: f.Kind,
		Prior: f.Prior, Episode: f.Episode, ReasonRef: f.ReasonRef, Inspection: f.Visit, CheckView: v.view}
}

// proofRef 按本单、门店、登记人、服务时间和受理命令生成服务端受控引用。
func (v *ArrivalWork) proofRef(kind, day string, cmd *ent.HcmCommand) string {
	d, m := v.docket, v.ticket.me
	at := cmd.CreatedAt
	if at.IsZero() {
		at = v.ticket.Now
	}
	ref := fmt.Sprintf("arr:%d:%d:%d:%d:%d:%d:%d:%d:%s", d.TenantID, d.BookID, d.CaseID, d.OrgID,
		int64(m.MembershipID), m.BindingID, at.UTC().UnixNano(), cmd.ID, kind)
	if day != "" {
		ref += ":day=" + day
	}
	return ref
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
	m := v.ticket.me
	// 登记证据固定责任人当时的绑定和自然人，不能只记到岗操作人。
	owner, err := followupDocketOwner(v.ticket.ctx, v.ticket.Tx, v.docket)
	if err != nil {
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

// receipt 只回编号、类别、版本、业务日和核实结果，不投影内部凭据。
func (v *ArrivalWork) receipt(row *ent.HcmPerArrival, state string) *api.PersonnelArrivalReceipt {
	day := ""
	if row.ActualDay != nil {
		day = row.ActualDay.Format(time.DateOnly)
	}
	result := ""
	switch row.Kind {
	case "VERIFY", "INVALID", "OBJECTION", "MISMATCH":
		result = row.Kind
	}
	return &api.PersonnelArrivalReceipt{ArrivalId: fmt.Sprint(row.ID), Edition: fmt.Sprint(row.FactNo), Kind: row.Kind,
		State: state, ActualDay: day, ReportedDay: perstore.ArrivalReportedDay(row), Result: result}
}

// detail 按时间顺序回读已登记事实及最新查验尝试。
func (v *ArrivalWork) detail() (*api.PersonnelArrivalDetailReply, error) {
	d := v.docket
	// 批量读取当前修订全部事实，再按事实顺序投影。
	rows, err := v.ticket.Tx.HcmPerArrival.Query().Where(fact.TenantID(d.TenantID), fact.BookID(d.BookID), fact.CaseID(d.CaseID),
		fact.RevisionID(d.RevisionID)).Order(ent.Asc(fact.FieldFactNo), ent.Asc(fact.FieldID)).All(v.ticket.ctx)
	if err != nil {
		return nil, err
	}
	out := &api.PersonnelArrivalDetailReply{CaseId: fmt.Sprint(d.CaseID), Version: fmt.Sprint(d.Version)}
	if err = v.arrivalDetails(rows, out); err != nil {
		return nil, err
	}
	// 当前状况取最近一次实到或亲验，最新查验尝试单列。
	out.State, out.ActualDay = arrivalState(rows)
	out.CheckState = v.checkState()
	// 当前执行状态、受阻原因和锁期依据单独投影。
	if err = v.detailMeta(out); err != nil {
		return nil, err
	}
	return out, nil
}

// detailMeta 投影当前执行状态及受阻锁定依据，不暴露内部尝试凭据。
func (v *ArrivalWork) detailMeta(out *api.PersonnelArrivalDetailReply) error {
	out.ExecutionState = v.exec.current.State
	out.Issue = v.exec.current.IssueCode
	proof, err := v.blockEvidence()
	if err != nil || proof == nil {
		return err
	}
	// 受阻证据摘要与锁期摘要同时回读。
	out.BlockDigest = proof.Digest
	basis, err := arrivalLockBasis(proof.Basis)
	if err != nil {
		return err
	}
	out.LockBasis = basis
	return nil
}

// blockEvidence 读取当前未封止指令上的受阻证据，非受阻或未登记时返回空。
func (v *ArrivalWork) blockEvidence() (*ent.HcmPerEvidence, error) {
	d := v.docket
	ins, err := v.ticket.Tx.HcmPerInstruction.Query().Where(instruction.TenantID(d.TenantID), instruction.BookID(d.BookID),
		instruction.ExecutionID(v.exec.execution.ID), instruction.SealedAtIsNil()).Only(v.ticket.ctx)
	// 无未封止指令或尚无受阻指针时没有锁期证据。
	if ent.IsNotFound(err) || err == nil && ins.CurrentBlockID == nil {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 只按当前修订和指针回查原受阻证据。
	proof, err := v.ticket.Tx.HcmPerEvidence.Query().Where(evidence.TenantID(d.TenantID), evidence.BookID(d.BookID),
		evidence.RevisionID(d.RevisionID), evidence.ID(*ins.CurrentBlockID)).Only(v.ticket.ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return proof, err
}

// arrivalLockBasis 只保留受阻原因、期间、公司和锁期，不投影内部摘要或旧尝试。
func arrivalLockBasis(raw []byte) (string, error) {
	var source map[string]json.RawMessage
	if err := json.Unmarshal(raw, &source); err != nil {
		return "", ErrConflict
	}
	// 按固定允许键筛选锁定依据。
	keep := map[string]json.RawMessage{}
	for _, key := range []string{"issue", "state", "from", "until", "companies", "locks", "cancelled"} {
		if val, ok := source[key]; ok {
			keep[key] = val
		}
	}
	// 重新编码为稳定 JSON 文本供受权回读。
	out, err := json.Marshal(keep)
	if err != nil {
		return "", ErrConflict
	}
	return string(out), nil
}

// arrivalFactReply 单条事实只投影类别、版本、业务日、受控结果和引用。
func arrivalFactReply(row *ent.HcmPerArrival) *api.PersonnelArrivalFact {
	day := ""
	if row.ActualDay != nil {
		day = row.ActualDay.Format(time.DateOnly)
	}
	result := ""
	switch row.Kind {
	case "VERIFY", "INVALID", "OBJECTION", "MISMATCH":
		result = row.Kind
	}
	return &api.PersonnelArrivalFact{Id: fmt.Sprint(row.ID), Kind: row.Kind, Edition: fmt.Sprint(row.FactNo),
		ActualDay: day, Inspected: row.Kind == "INSPECT", ReportedDay: perstore.ArrivalReportedDay(row), Result: result,
		Actor: row.ActorKey, RecordedAt: row.CreatedAt.UTC().Format(time.RFC3339Nano), Reference: row.ProofRef}
}

// openArrivalReason 只按当前读取权限解封本命令密封说明；无读取凭证时留空不扩权。
func (v *ArrivalWork) openArrivalReason(row *ent.HcmPerArrival) string {
	// 无说明或密文与命令不匹配时不得尝试解封。
	secretRow, ok := v.arrivalSecret(row)
	if !ok {
		return ""
	}
	// 只有当前装配提供企业读取凭证时才解封，避免扩权。
	facility := perstore.Vault(v.ticket.ctx)
	if facility == nil {
		return ""
	}
	// 按密文登记的密钥版本取用读取信封，不可用时只留空。
	envelope := facility.Reader(secretRow.TenantID, secretRow.Item, secretRow.KeyVersion)
	if envelope == nil {
		return ""
	}
	// 使用原密钥引用和密文解封，失败不得返回任何原文。
	ref := per.SecretRef{Tenant: secretRow.TenantID, UID: secretRow.UID, Item: secretRow.Item, Version: secretRow.KeyVersion}
	raw, err := envelope.Open(ref, *secretRow.Cipher)
	defer clear(raw)
	if err != nil {
		return ""
	}
	return string(raw)
}

// arrivalSecret 核验说明归属当前租户、原命令和密文摘要，防止调换密文。
func (v *ArrivalWork) arrivalSecret(row *ent.HcmPerArrival) (*ent.HcmPerSecret, bool) {
	if row.ReasonRef == nil {
		return nil, false
	}
	secretRow, err := v.ticket.Tx.HcmPerSecret.Query().Where(secret.TenantID(row.TenantID), secret.ID(*row.ReasonRef)).Only(v.ticket.ctx)
	if err != nil || secretRow.Cipher == nil || secretRow.Item != "DECISION_REASON" || secretRow.CommandID == nil || *secretRow.CommandID != row.CommandID {
		return nil, false
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(*secretRow.Cipher))
	if secretRow.Digest != digest && secretRow.Digest != orgDigest(*secretRow.Cipher) {
		return nil, false
	}
	return secretRow, true
}

// arrivalState 以最后一条实到定当前状况，消息不覆盖已保存的实到但不写实际日。
func arrivalState(rows []*ent.HcmPerArrival) (string, string) {
	state, day := "NONE", ""
	for _, row := range rows {
		// 实到、消息和亲验按事实顺序推进，旧消息不改变后续结论。
		switch row.Kind {
		case "REPORT":
			// 实到才写实际到岗日。
			if row.ActualDay != nil {
				state, day = "REPORTED", row.ActualDay.Format(time.DateOnly)
			}
		case "MESSAGE":
			// 仅有消息且尚无实到时只标消息待核。
			if state == "NONE" {
				state = "MESSAGE"
			}
		case "INSPECT":
			// 亲验只在已报到后推进为已亲验。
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
