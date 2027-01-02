// 派发和实际处理分属两个事务，两次都重新核对当前授权与原件。
package directory

import (
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"
)

// entryCall 按指令本身构造请求，不接受外来尝试号。
func (t *entryExecution) entryCall(mode string) EntryCall {
	return EntryCall{Identity: t.current.Identity, Attempt: t.current.AttemptNo, Mode: mode, RevisionID: t.row.ID}
}

// inspectEntry 服务失联时不授予操作资格。未核准的到岗状态不能用于终止。
func (t *entryExecution) inspectEntry(mode string) error {
	// 正式登记只走本地核准，不允许历史外部处理方替代本次亲验。
	if t.body.Issued != nil || t.body.Term != nil {
		t.processor = nil
	}
	if t.body.Term != nil {
		if err := t.inspectTerm(); err != nil {
			return err
		}
	} else if t.processor != nil {
		// 只有入职可以装配外部处理方。
		facts, err := t.processor.Inspect(t.ctx, t.Tx, t.entryCall(mode))
		if err != nil {
			return err
		}
		t.facts = facts
	} else if err := t.inspectLocal(); err != nil {
		return err
	}
	// 仅对旧批准可实际派发的尝试补查新锁，原号回查不因后来启锁而中断。
	if err := t.buildGate(); err != nil || mode != "DISPATCH" || t.owners != nil || t.entryIssue() != "" {
		return err
	}
	return t.legacyPeriods()
}

// buildGate 原经办资格与实办人分开核查，真实投递与预览共用本次锁内的事实。
func (t *entryExecution) buildGate() error {
	a := t.Value.Owner
	m := t.team.Members[a.MemberID]
	cause, err := t.approvedOwnerCause()
	if err != nil {
		return err
	}
	// 已批准入职的永久失效由本次原绑定核查决定，不能沿用上一次受阻结论。
	t.gate = per.EntryGate{Original: a, Current: workActor(m), Active: m != nil, Granted: t.permit(m, "entry", "submit", "DRAFT"),
		OwnerCause: cause, Service: t.facts.Service, Dependencies: t.facts.Arrived && t.facts.Evidence != "", Permanent: t.ended}
	if t.facts.Service && t.facts.Permanent && !t.facts.Arrived && t.facts.Evidence != "" {
		t.gate.Permanent = true
	}
	// 已登记取消不得以滞后的到岗通知越过复核。
	if t.current.IssueCode == "PER_CANCEL" {
		t.gate.Dependencies = false
	}
	t.gate.Frozen = t.originalEntry()
	return nil
}

// approvedOwnerCause 仅凭原批准核实经办资格，接手后仍查冻结提交人，未登记的旧流程维持原规则。
func (t *entryExecution) approvedOwnerCause() (string, error) {
	if t.registered == nil || t.registered.Docket.Kind != "ENTRY" || t.row.FormKey != "entry" || t.Value.State != "APPROVED" {
		return "", nil
	}
	a := t.Value.Owner
	b, err := t.Tx.HcmPersonBinding.Get(t.ctx, a.BindingID)
	if err != nil {
		return "", err
	}
	cause, err := t.handlerCause(a, b)
	if err != nil {
		return "", err
	}
	// 普通流程只在已受阻后查结束段。登记入职要从首次登记起每次复查，离职或停用时不据此阻断。
	t.bindingEnd = t.bindingEndProof(cause, b)
	t.ended = t.bindingEnd != ""
	return cause, nil
}

// originalEntry 重建受理时的摘要，核对来源、名额凭据、材料和全部业务字段。
func (t *entryExecution) originalEntry() bool {
	var s struct {
		DraftVersion int64              // 送审前的版本
		Seat         perstore.SeatProof // 冻结的预占依据
	}
	if json.Unmarshal(t.row.Snapshot, &s) != nil || s.DraftVersion <= 0 {
		return false
	}
	// 异动的核准对象是原雇佣和旧属性。
	if t.body.Term != nil {
		return t.originalTerm(s.DraftVersion)
	}
	day, err := time.Parse(time.DateOnly, t.body.Data.GetArrivalDate())
	if err != nil {
		return false
	}
	// 使用当前事务的核准版本，失效资料不再认可。
	t.day = day
	clone := *t.approvalTicket
	digest, err := clone.approvalDigest(s.DraftVersion)
	return err == nil && digest == t.current.Identity.InputDigest && orgDigest(s.Seat) == orgDigest(clone.seat) && t.openClaim()
}

// originalTerm 送审内容和同轴预约缺一不可。
func (t *entryExecution) originalTerm(version int64) bool {
	if t.term == nil {
		return false
	}
	digest, err := t.term.frozenTerm(version)
	return err == nil && digest == t.current.Identity.InputDigest && t.openClaim()
}

// openClaim 原业务行和受理内容仍属于本指令。
func (t *approvalTicket) openClaim() bool {
	r, p := t.row, t.body
	ok, err := t.Tx.HcmPerClaim.Query().Where(hcmperclaim.TenantID(r.TenantID), hcmperclaim.BookID(r.BookID), hcmperclaim.RevisionID(r.ID),
		hcmperclaim.SourceSystem(p.SourceSystem), hcmperclaim.SourceKind(t.sourceKind()), hcmperclaim.SourceKey(t.claimKey()), hcmperclaim.SourceVersion(p.Version),
		hcmperclaim.Digest(t.claimDigest()), hcmperclaim.State("OPEN")).Exist(t.ctx)
	return err == nil && ok
}

// entryIssue 只返回稳定业务类别，不泄露成员或材料。
func (t *entryExecution) entryIssue() string {
	g := t.gate
	switch {
	case !g.InitiatorReady(t.current.Identity.HandlerCode):
		return "PER_INITIATOR"
	case !g.Service:
		return "PER_SERVICE"
	case !g.Frozen:
		return "PER_FROZEN"
	case !g.Dependencies || g.Permanent:
		return "PER_ARRIVAL"
	}
	return ""
}

// ErrEntryOwnerLapsed 原经办人的入职授权已过期或被收回，只说明原因和处理办法，不带任何人的信息。
var ErrEntryOwnerLapsed = fmt.Errorf("原经办人的入职办理授权已过期或被收回: %w", ErrConflict)

// ownerRefusal 仅核实为原经办人失去授权时说明原因。换绑续授权也不能恢复，和其他变化一样要求重新核对。
func (t *entryExecution) ownerRefusal() error {
	if t.entryIssue() == "PER_INITIATOR" && t.gate.OwnerCause == "SCOPE_LOST" {
		return ErrEntryOwnerLapsed
	}
	return ErrConflict
}

// confirmEntry 由实际确认人和本代原单共同约束派发，回查已发尝试不要求重新确认。
func (t *entryExecution) confirmEntry(action string) error {
	v := t.registered
	if action == "DISPATCH" {
		if t.registeredTransfer() && !t.transferDue() {
			return ErrConflict
		}
		if err := perstore.CheckDocket(t.ctx, t.Tx, v.Docket, action); err != nil {
			return err
		}
	}
	if v.Docket.Kind != "ENTRY" {
		return nil
	}
	return t.inspectArrival(action)
}

// inspectArrival 查回执仍须取真实查验，但不再要求当前查询人就是原查验人。
func (t *entryExecution) inspectArrival(action string) error {
	if action == "NO_SHOW" {
		return t.noShowOwner()
	}
	if action != "DISPATCH" {
		return nil
	}
	return t.confirmInspector()
}

// loadVisit 在装配正式核准资料前读入本代签署，未到和异常处置不创建确认。
func (t *entryExecution) loadVisit(action string) error {
	v := t.registered
	if v.Docket.Kind != "ENTRY" {
		return nil
	}
	if err := v.Arrival(t.ctx, t.Tx); err != nil {
		return err
	}
	// 仅实际派发可使用尚未确认的亲验，回查不创建确认。
	if action == "DISPATCH" && v.Inspection == nil {
		return v.PendingVisit(t.ctx, t.Tx)
	}
	return nil
}

// confirmInspector 派发前复查亲验人、原始凭据和同名核实，不能由接手指派代替。
func (t *entryExecution) confirmInspector() error {
	v := t.registered
	if v.Inspection == nil || !data.ArrivalWindow(v.Docket.Stage, "INSPECT") || v.Inspection.PrincipalKey != nil {
		return ErrConflict
	}
	if a := t.auto; a != nil && (v.Inspection.ID != a.visit.Inspection || valueOf(v.Inspection.PriorID) != a.visit.Fact) {
		return ErrConflict
	}
	// 亲验人不能由接手或管理员身份替代。
	m := v.Actor
	if v.Inspection.BindingID != m.BindingID || v.Inspection.MemberID != int64(m.MemberID) || v.Inspection.ActorKey != m.PersonKey || t.partyRoot(m.PersonKey) == t.partyRoot(v.Docket.SubjectKey) {
		return ErrForbidden
	}
	return t.namesReady()
}

// noShowOwner 原人失范围、换绑或冻结内容变化时不能凭一句未到岗关闭原单。
func (t *entryExecution) noShowOwner() error {
	if !t.gate.InitiatorReady(t.current.Identity.HandlerCode) || !t.gate.Frozen {
		return t.ownerRefusal()
	}
	if err := t.namesReady(); err != nil {
		return err
	}
	if t.nameRetry || t.nameRefresh != nil {
		return ErrConflict
	}
	return nil
}
