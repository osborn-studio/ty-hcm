// 交接事项的查看、办结、追加更正和人工核对沿用审批原单锁与命令受理。
package directory

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	deliver "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	evidence "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	follow "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// followupWork 只在锁内有效，保留原单、办理稿和当前事项。
type followupWork struct {
	x     *workSession        // 本事务会话
	t     *approvalTicket     // 已核原单、修订、执行和授权
	d     *ent.HcmPerDocket   // 当前办理稿
	row   *ent.HcmPerFollowup // 本事务锁住的事项
	actor data.FollowupActor  // 当前实际办理身份
	owner data.FollowupOwner  // 登记或合法接手后的当前责任人
}

// followupInput 承接入口原始编号，逐项校验后再定位原单。
type followupInput struct {
	caseID   string // 原单原文
	followup string // 事项原文
	edition  string // 版次原文
	version  string // 并发版本原文
	request  string // 本次请求号
}

// followupRaw 收集入口原文，避免方法参数超过上限。
type followupRaw struct {
	caseID, followup, edition, version, request string // 入口十进制编号与请求号原文
}

// ReadFollowups 回读原单的全部事项版本和追加说明。
func (w Workflow) ReadFollowups(ctx context.Context, in *api.PersonnelFollowupQuery) (*api.PersonnelFollowupReply, error) {
	id, err := per.RecordID(in.GetCaseId())
	if err != nil || fmt.Sprint(id) != in.GetCaseId() {
		return nil, ErrInvalid
	}
	var out *api.PersonnelFollowupReply
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: id}, false, func(x *workSession) error {
		ts, err := x.approvalTickets(id)
		if err != nil || len(ts) != 1 || ts[0].owners == nil {
			return roles.ErrNotFound
		}
		t, d := ts[0], ts[0].owners.docket
		// 整单查看沿用既有目录授权；无整单权的负责人仍可查看自己的事项。
		if d == nil {
			return ErrForbidden
		}
		out, err = x.readFollowups(t, d, followupPermit(x, t, d, false))
		return err
	})
	return out, err
}

// CloseFollowup 责任人办结本人在无下游系统时负责的人工事项。
func (w Workflow) CloseFollowup(ctx context.Context, in *api.PersonnelFollowupClose) (*api.PersonnelFollowupReceipt, error) {
	v, err := newFollowupInput(followupRaw{caseID: in.GetCaseId(), followup: in.GetFollowupId(), edition: in.GetExpectedEdition(), version: in.GetExpectedVersion(), request: in.GetRequestId()})
	if err != nil || v.edition == "" || v.version == "" || !perstore.FollowupRef(in.GetProofRef()) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelFollowupReceipt
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: v.caseNo()}, true, func(x *workSession) error {
		work, err := x.followupWork(v, true)
		if err != nil {
			return err
		}
		out, err = work.close(v, in.GetProofRef())
		return err
	})
	return out, err
}

// CorrectFollowup 对已完成事项追加下一版，原记录保留为只读前件。
func (w Workflow) CorrectFollowup(ctx context.Context, in *api.PersonnelFollowupCorrect) (*api.PersonnelFollowupReceipt, error) {
	v, err := newFollowupInput(followupRaw{caseID: in.GetCaseId(), followup: in.GetFollowupId(), edition: in.GetExpectedEdition(), version: in.GetExpectedVersion(), request: in.GetRequestId()})
	if err != nil || v.edition == "" || v.version == "" || !perstore.FollowupRef(in.GetProofRef()) || !followupBusinessKey(in.GetCorrectionKey()) || in.GetDifferenceRef() != "" && !perstore.FollowupRef(in.GetDifferenceRef()) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelFollowupReceipt
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: v.caseNo()}, true, func(x *workSession) error {
		work, err := x.followupWork(v, true)
		if err != nil {
			return err
		}
		out, err = work.correct(v, in)
		return err
	})
	return out, err
}

// AddFollowupNote 只追加说明证据，原结论、版次和下游投递均不改变。
func (w Workflow) AddFollowupNote(ctx context.Context, in *api.PersonnelFollowupNoteRequest) (*api.PersonnelFollowupReceipt, error) {
	v, err := newFollowupInput(followupRaw{caseID: in.GetCaseId(), followup: in.GetFollowupId(), edition: in.GetExpectedEdition(), version: in.GetExpectedVersion(), request: in.GetRequestId()})
	if err != nil || v.edition == "" || v.version == "" || !followupBusinessKey(in.GetNoteKey()) || !perstore.FollowupRef(in.GetProofRef()) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelFollowupReceipt
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: v.caseNo()}, true, func(x *workSession) error {
		work, err := x.followupWork(v, true)
		if err != nil {
			return err
		}
		out, err = work.note(v, in.GetNoteKey(), in.GetProofRef())
		return err
	})
	return out, err
}

// ManualCheckFollowup 无外部系统时把投递意图转人工核对，不发起外部发送。
func (w Workflow) ManualCheckFollowup(ctx context.Context, in *api.PersonnelFollowupManualCheck) (*api.PersonnelFollowupDeliveryReceipt, error) {
	v, err := newFollowupInput(followupRaw{caseID: in.GetCaseId(), followup: in.GetFollowupId(), version: in.GetExpectedVersion(), request: in.GetRequestId()})
	if err != nil || v.version == "" || !perstore.FollowupRef(in.GetProofRef()) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelFollowupDeliveryReceipt
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: v.caseNo()}, true, func(x *workSession) error {
		work, err := x.followupWork(v, true)
		if err != nil {
			return err
		}
		out, err = work.manual(v, in.GetProofRef())
		return err
	})
	return out, err
}

// RecordFollowupDelivery 登记人工核对取回的结论，真实回执按既有确认规则回写。
func (w Workflow) RecordFollowupDelivery(ctx context.Context, in *api.PersonnelFollowupDeliveryResult) (*api.PersonnelFollowupDeliveryReceipt, error) {
	v, err := newFollowupInput(followupRaw{caseID: in.GetCaseId(), followup: in.GetFollowupId(), version: in.GetExpectedVersion(), request: in.GetRequestId()})
	if err != nil || v.version == "" || !perstore.FollowupRef(in.GetProofRef()) || !manualDeliveryResult(in.GetResult()) {
		return nil, ErrInvalid
	}
	// 终态回执必须同时带逐项回执键和受控引用。
	if manualDeliveryTerminal(in.GetResult()) && (in.GetReceiptKey() == "" || in.GetReceiptRef() == "" || !perstore.FollowupRef(in.GetReceiptKey()) || !perstore.FollowupRef(in.GetReceiptRef())) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelFollowupDeliveryReceipt
	err = w.runPERScope(ctx, &data.PERApprovalScope{Case: v.caseNo()}, true, func(x *workSession) error {
		work, err := x.followupWork(v, true)
		if err != nil {
			return err
		}
		out, err = work.result(v, in)
		return err
	})
	return out, err
}

// newFollowupInput 规范校验编号，拒绝对空值或非规范文本的宽松纠正。
func newFollowupInput(raw followupRaw) (followupInput, error) {
	v := followupInput(raw)
	if !validKey(raw.request) || !canonicalRecord(raw.caseID) || !canonicalRecord(raw.followup) {
		return followupInput{}, ErrInvalid
	}
	// 日期类入口需要版次和版本，人工投递入口只带事项版本。
	for _, value := range []string{raw.edition, raw.version} {
		if value != "" && !canonicalRecord(value) {
			return followupInput{}, ErrInvalid
		}
	}
	return v, nil
}

// canonicalRecord 只接受正的规范十进制编号文本。
func canonicalRecord(raw string) bool {
	n, err := per.RecordID(raw)
	return err == nil && fmt.Sprint(n) == raw
}

// mustRecordID 仅在已核文本上取正整数，供规范比较。
func mustRecordID(raw string) int64 { n, _ := per.RecordID(raw); return n }

// caseNo 返回已校验的原单号。
func (v followupInput) caseNo() int64 { return mustRecordID(v.caseID) }

// followupNo 返回已校验的事项号。
func (v followupInput) followupNo() int64 { return mustRecordID(v.followup) }

// editionNo 返回页面所见版次。
func (v followupInput) editionNo() int64 { return mustRecordID(v.edition) }

// versionNo 返回页面所见并发版本。
func (v followupInput) versionNo() int64 { return mustRecordID(v.version) }

// followupBusinessKey 复用业务键规则校验更正与说明凭据。
func followupBusinessKey(key string) bool {
	v, err := per.BusinessKey(key)
	return err == nil && v == key
}

// manualDeliveryResult 只接受设计规定的本地人工结果类别。
func manualDeliveryResult(result string) bool {
	return slices.Contains([]string{"UNRESOLVED", "NOT_RECEIVED", "ACCEPTED", "CLOSED", "REJECTED"}, result)
}

// manualDeliveryTerminal 区分人工取回的终态回执与仍待核实的记录。
func manualDeliveryTerminal(result string) bool {
	return slices.Contains([]string{"ACCEPTED", "CLOSED", "REJECTED"}, result)
}

// followupWork 加载并锁定原单、当前办理稿及目标事项。
func (x *workSession) followupWork(v followupInput, write bool) (*followupWork, error) {
	t, d, err := x.followupTicket(v.caseNo(), write)
	if err != nil {
		return nil, err
	}
	row, err := x.followupRow(d, v.followupNo())
	if err != nil {
		return nil, err
	}
	owner, _, err := followupOwner(x, d, row)
	if err != nil {
		return nil, err
	}
	actor := data.FollowupActor{Member: int64(x.me.MembershipID), Binding: x.me.BindingID, Key: x.me.Person}
	return &followupWork{x: x, t: t, d: d, row: row, actor: actor, owner: owner}, nil
}

// followupTicket 锁内重验当前原单与门店办理资格。
func (x *workSession) followupTicket(caseID int64, write bool) (*approvalTicket, *ent.HcmPerDocket, error) {
	rows, err := x.approvalTickets(caseID)
	if err != nil || len(rows) != 1 || rows[0].owners == nil {
		return nil, nil, roles.ErrNotFound
	}
	t, d := rows[0], rows[0].owners.docket
	if d == nil || d.CaseID != caseID || !followupPermit(x, t, d, write) {
		return nil, nil, ErrForbidden
	}
	return t, d, nil
}

// followupRow 锁定本原单的指定事项，归属原单才可继续。
func (x *workSession) followupRow(d *ent.HcmPerDocket, id int64) (*ent.HcmPerFollowup, error) {
	row, err := x.Tx.HcmPerFollowup.Query().Where(follow.TenantID(d.TenantID), follow.BookID(d.BookID), follow.ID(id), follow.CaseID(d.CaseID)).ForUpdate().Only(x.ctx)
	if ent.IsNotFound(err) {
		return nil, roles.ErrNotFound
	}
	return row, err
}

// readFollowups 按稳定明细和版次读取事项；无整单查看权时仅保留当前责任人自己的项。
func (x *workSession) readFollowups(t *approvalTicket, d *ent.HcmPerDocket, all bool) (*api.PersonnelFollowupReply, error) {
	rows, err := x.Tx.HcmPerFollowup.Query().Where(follow.TenantID(d.TenantID), follow.BookID(d.BookID), follow.CaseID(d.CaseID)).
		Order(ent.Asc(follow.FieldItemKey), ent.Asc(follow.FieldFromDay), ent.Asc(follow.FieldEdition), ent.Asc(follow.FieldID)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	if !all {
		// 负责人过滤只按批量登记证据和当前办理稿责任身份计算。
		rows, err = x.followupReadableRows(d, rows)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			return nil, ErrForbidden
		}
	}
	// 先批量取齐投递和说明，再按稳定顺序投影给页面。
	states, err := x.followupDeliveries(d, rows)
	if err != nil {
		return nil, err
	}
	out := &api.PersonnelFollowupReply{CaseId: fmt.Sprint(d.CaseID)}
	// 每个版本保留原编号、前件及受控依据，供页面核对最新链。
	for _, row := range rows {
		out.Items = append(out.Items, followupItemReply(row, states[row.ID]))
	}
	notes, err := x.followupNotes(d, rows)
	if err != nil {
		return nil, err
	}
	out.Notes = notes
	return out, nil
}

// followupReadableRows 只保留当前登录人作为责任人的事项，避免循环逐行查库。
func (x *workSession) followupReadableRows(d *ent.HcmPerDocket, rows []*ent.HcmPerFollowup) ([]*ent.HcmPerFollowup, error) {
	if len(rows) == 0 || x.me == nil || x.me.Person == "" {
		return nil, nil
	}
	owners, err := data.RegistrationOwners(x.ctx, x.Tx, d.TenantID, d.BookID, followupRowIDs(rows))
	if err != nil {
		return nil, err
	}
	current, err := followupDocketOwner(x.ctx, x.Tx, d)
	if err != nil {
		return nil, err
	}
	// 接手记录只需在出现不同责任人时查询一次。
	takeover := followupTakeoverCheck{x: x, d: d, owner: current}
	var visible []*ent.HcmPerFollowup
	for _, row := range rows {
		owner, err := takeover.forRow(row.OwnerMember, owners[row.ID])
		if err == nil && followupActorMatches(x, owner) {
			visible = append(visible, row)
		}
	}
	return visible, nil
}

// followupTakeoverCheck 缓存接手记录查询，避免按事项逐行访问数据库。
type followupTakeoverCheck struct {
	x      *workSession       // 本事务会话
	d      *ent.HcmPerDocket  // 当前办理稿
	owner  data.FollowupOwner // 当前办理稿责任人
	loaded bool               // 是否已核对接手记录
	valid  bool               // 是否存在有效接手记录
}

// forRow 返回该事项当前可办理的责任人，旧行缺登记身份时只认现办理稿成员一致项。
func (c *followupTakeoverCheck) forRow(member int64, registered data.FollowupOwner) (data.FollowupOwner, error) {
	if followupOwnerReady(registered) {
		if registered.Member != member {
			return data.FollowupOwner{}, roles.ErrForbidden
		}
		if sameFollowupOwner(registered, c.owner) {
			return registered, nil
		}
		// 仅经已记录接手变更到现责任人时才认可新责任人。
		if !c.loaded {
			ok, err := followupTakeoverRecorded(c.x.ctx, c.x.Tx, c.d, c.owner)
			if err != nil {
				return data.FollowupOwner{}, err
			}
			c.loaded, c.valid = true, ok
		}
		if c.valid {
			return c.owner, nil
		}
		return registered, nil
	}
	if c.owner.Member != member {
		return data.FollowupOwner{}, roles.ErrForbidden
	}
	return c.owner, nil
}

// followupDeliveries 一次取齐本原单的逐日投递状态，不在循环中查询。
func (x *workSession) followupDeliveries(d *ent.HcmPerDocket, rows []*ent.HcmPerFollowup) (map[int64]string, error) {
	states := map[int64]string{}
	if len(rows) == 0 {
		return states, nil
	}
	ids := followupRowIDs(rows)
	deliveries, err := x.Tx.HcmPerDelivery.Query().Where(deliver.TenantID(d.TenantID), deliver.BookID(d.BookID), deliver.Kind("HANDOFF"), deliver.FollowupIDIn(ids...)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range deliveries {
		states[followupID(row.FollowupID)] = row.State
	}
	return states, nil
}

// followupNotes 只投影追加说明的凭据号和受控引用。
func (x *workSession) followupNotes(d *ent.HcmPerDocket, rows []*ent.HcmPerFollowup) ([]*api.PersonnelFollowupNote, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	evs, err := x.followupNoteRows(d, followupRowIDs(rows))
	if err != nil {
		return nil, err
	}
	return followupNoteReply(evs), nil
}

// followupRowIDs 按事项版本顺序取全部行号。
func followupRowIDs(rows []*ent.HcmPerFollowup) []int64 {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids
}

// followupNoteRows 一次取齐说明证据，不在版本循环内查询。
func (x *workSession) followupNoteRows(d *ent.HcmPerDocket, ids []int64) ([]*ent.HcmPerEvidence, error) {
	return x.Tx.HcmPerEvidence.Query().Where(evidence.TenantID(d.TenantID), evidence.BookID(d.BookID),
		evidence.FollowupIDIn(ids...), evidence.ProofKind("NOTE")).Order(ent.Asc(evidence.FieldID)).All(x.ctx)
}

// followupNoteReply 只输出说明凭据和受控引用。
func followupNoteReply(evs []*ent.HcmPerEvidence) []*api.PersonnelFollowupNote {
	out := make([]*api.PersonnelFollowupNote, 0, len(evs))
	for _, ev := range evs {
		// 说明内容只读取原记录的受控引用，不投影证据摘要正文。
		var basis struct {
			Proof string `json:"proof"` // 受控说明引用
		}
		_ = json.Unmarshal(ev.Basis, &basis)
		key := ""
		if ev.ProofKey != nil {
			key = *ev.ProofKey
		}
		out = append(out, &api.PersonnelFollowupNote{Key: key, Proof: basis.Proof, Edition: fmt.Sprint(ev.Edition)})
	}
	return out
}

// followupItemReply 只返回编号、期间、状态和受控引用。
func followupItemReply(row *ent.HcmPerFollowup, deliveryState string) *api.PersonnelFollowupItem {
	out := &api.PersonnelFollowupItem{Id: fmt.Sprint(row.ID), Edition: fmt.Sprint(row.Edition), Version: fmt.Sprint(row.Version),
		Kind: row.Kind, Routing: row.Routing, Day: followupDay(row), Status: row.Status, OwnerMemberId: fmt.Sprint(row.OwnerMember),
		ProofRef: row.ProofRef, Superseded: row.SupersededAt != nil, DeliveryState: deliveryState}
	if row.PriorID != nil {
		out.PriorId = fmt.Sprint(*row.PriorID)
	}
	if row.CorrectionKey != nil {
		out.CorrectionKey = *row.CorrectionKey
	}
	return out
}

// request 绑定原单、修订、事项和业务值摘要，换义重放即拒绝。
func (v *followupWork) request(actionCode, request string, extra ...any) flow.Request {
	d := v.d
	digest := orgDigest(append([]any{actionCode, d.TenantID, d.BookID, d.CaseID, v.row.ID, d.RevisionID}, extra...)...)
	return flow.Request{TenantID: uint32(d.TenantID), BookID: d.BookID, ActorKey: v.t.personnelActor(v.t.me.BindingID),
		ActionCode: actionCode, ObjectKey: caseRef(d.CaseID), RequestKey: request, Digest: digest}
}

// begin 先查同请求旧命令，新受理才写命令并回填事项编号。
func (v *followupWork) begin(req flow.Request) (*ent.HcmCommand, *ent.HcmPerFollowup, error) {
	old, err := v.x.prior(req)
	if err != nil {
		return nil, nil, err
	}
	if old != nil {
		row, e := v.x.replayFollowup(old)
		return old, row, e
	}
	// 已被更正替代的旧行不再作为新请求目标，不新增命令或事件。
	if v.row.SupersededAt != nil {
		return nil, nil, ErrConflict
	}
	cmd, err := v.x.record(req, fmt.Sprint(v.row.ID), "COMPLETED")
	return cmd, nil, err
}

// replayFollowup 只按原命令登记的事项行回读，不改写后续版本。
func (x *workSession) replayFollowup(old *ent.HcmCommand) (*ent.HcmPerFollowup, error) {
	id, err := per.RecordID(old.ResultRef)
	if err != nil {
		return nil, roles.ErrConflict
	}
	row, err := x.Tx.HcmPerFollowup.Get(x.ctx, id)
	if err != nil {
		return nil, err
	}
	return row, nil
}

// finishCommand 把受理结果关联到原命令，审计事件同事务提交。
func (v *followupWork) finishCommand(cmd *ent.HcmCommand, row *ent.HcmPerFollowup, before int64, actionCode string) error {
	if cmd == nil {
		return roles.ErrConflict
	}
	if _, err := v.x.Tx.HcmCommand.UpdateOneID(cmd.ID).SetResultRef(fmt.Sprint(row.ID)).Save(v.t.ctx); err != nil {
		return err
	}
	_, err := v.x.log(cmd, caseRef(v.d.CaseID), workLog{Revision: v.t.row.RevisionNo, Before: before, After: row.Version,
		Receipt: map[string]any{"followup": row.ID, "edition": row.Edition, "status": row.Status, "action": actionCode}})
	return err
}

// receipt 只回传受控编号和当前结论，不包含资料原文。
func (v *followupWork) receipt(row *ent.HcmPerFollowup) (*api.PersonnelFollowupReceipt, error) {
	state, err := v.x.followupDeliveryState(row)
	if err != nil {
		return nil, err
	}
	out := &api.PersonnelFollowupReceipt{FollowupId: fmt.Sprint(row.ID), Edition: fmt.Sprint(row.Edition), Version: fmt.Sprint(row.Version),
		Status: row.Status, Kind: row.Kind, Routing: row.Routing, Day: followupDay(row), ProofRef: row.ProofRef, DeliveryState: state}
	if row.PriorID != nil {
		out.PriorId = fmt.Sprint(*row.PriorID)
	}
	if row.CorrectionKey != nil {
		out.CorrectionKey = *row.CorrectionKey
	}
	return out, nil
}

// followupDeliveryState 读取本事项的逐日投递状态，无投递返回空。
func (x *workSession) followupDeliveryState(row *ent.HcmPerFollowup) (string, error) {
	if row.Routing == "MANUAL" {
		return "", nil
	}
	d, err := x.Tx.HcmPerDelivery.Query().Where(deliver.TenantID(row.TenantID), deliver.BookID(row.BookID), deliver.Kind("HANDOFF"), deliver.FollowupID(row.ID)).Only(x.ctx)
	if ent.IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return d.State, nil
}

// close 先由既有判定层核准办结条件，再在锁内推进事项状态。
func (v *followupWork) close(in followupInput, proof string) (*api.PersonnelFollowupReceipt, error) {
	req := v.request("PER_FOLLOWUP_CLOSE", in.request, in.followup, in.edition, in.version, proof)
	cmd, old, err := v.begin(req)
	if err != nil {
		return nil, err
	}
	if old != nil {
		return v.receipt(old)
	}
	updated, err := v.closeApply(cmd, in, proof)
	if err != nil {
		return nil, err
	}
	return v.receipt(updated)
}

// closeApply 核对现行版本、既有判定和原版本更新，再登记命令审计。
func (v *followupWork) closeApply(cmd *ent.HcmCommand, in followupInput, proof string) (*ent.HcmPerFollowup, error) {
	edition, version := in.editionNo(), in.versionNo()
	if v.row.Edition != edition || v.row.Version != version {
		return nil, ErrConflict
	}
	// 办结只复用既有判定层，不另立责任人及状态规则。
	dec, err := perstore.DecideExitFollowup(v.facts(), perstore.FollowupEdit{SourceItem: v.row.ItemKey, Expected: followupRef(v.row),
		Actor: workActor(v.t.me), Authorized: true, Action: "CLOSE", Proof: proof})
	if err != nil || dec.Action != "CLOSE" {
		return nil, ErrConflict
	}
	// 原版本条件更新后同事务登记命令及审计事件。
	before := v.row.Version
	v.actor.Command = cmd.ID
	updated, err := data.CloseFollowup(v.t.ctx, v.t.Tx, data.FollowupClose{Tenant: v.row.TenantID, Book: v.row.BookID, Followup: v.row.ID,
		Actor: v.actor, Proof: proof, Edition: edition, Version: version, At: v.t.Now})
	if err != nil {
		return nil, entryEditError(err)
	}
	if err = v.finishCommand(cmd, updated, before, "PER_FOLLOWUP_CLOSE"); err != nil {
		return nil, err
	}
	return updated, nil
}

// facts 把锁内现行行交给既有判定层，不另立一套规则。
func (v *followupWork) facts() perstore.FollowupFacts {
	owner := v.owner.Member
	if owner == 0 {
		owner = v.row.OwnerMember
	}
	return perstore.FollowupFacts{Item: v.row.ItemKey, Period: followupPeriod(v.row), ID: v.row.ID, Edition: v.row.Edition, Version: v.row.Version,
		Owner: uint32(owner), Kind: v.row.Kind, Status: v.row.Status, Proof: v.row.ProofRef, Downstream: v.row.Routing != "MANUAL"}
}
