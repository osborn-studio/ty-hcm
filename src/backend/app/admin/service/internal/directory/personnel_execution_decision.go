// 关闭的提出、核实和失效分列保存，原单经办与独立处置人不能相互代办。
package directory

import (
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseries"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"strconv"
)

// noArrival 同一命令核实确实没来。既不能用处理方未就绪替代核实，也不能以旧取消覆盖报到和号尽。
func (t *entryExecution) noArrival(reason string) error {
	if !per.AbsenceConfirmed("ABSENT", reason) {
		return ErrConflict
	}
	return t.mayRecordAbsence()
}

// mayRecordAbsence 工作台和确认命令共用到岗事实，确认时另核实际填写的原因。
func (t *entryExecution) mayRecordAbsence() error {
	// 计划已落实或申请已经退撤才开放确未到，仍须核实原单没有生效。
	if !data.ArrivalWindow(t.registered.Docket.Stage, "NO_SHOW") || t.registered.Docket.EmploymentID != nil {
		return ErrConflict
	}
	if t.registered.Confirmation != nil || t.closing.Waiting != nil || t.current.AttemptNo != 0 || t.current.IssueCode == "PER_CANCEL" {
		return ErrConflict
	}
	if !t.validAbsence() {
		return ErrConflict
	}
	// 锁内贯穿当前原单的全部修订检查报到、未核消息和已核实结果。
	r := t.row
	rows, err := t.Tx.HcmPerArrival.Query().Where(a.TenantID(r.TenantID), a.BookID(r.BookID), a.CaseID(r.CaseID)).All(t.ctx)
	if err != nil {
		return err
	}
	if arrivalAbsenceBlocked(rows) {
		return ErrConflict
	}
	return t.checkExhaustion()
}

// validAbsence 有效核准仍在等到岗时，本店确认权人凭当次签署作出明确结论。保留旧核准明确撤销的路径。
func (t *entryExecution) validAbsence() bool {
	f := t.facts
	if t.body.Issued != nil {
		return t.issuedAbsence()
	}
	if !f.Service || f.Arrived || f.Evidence == "" {
		return false
	}
	if t.closing.Cause == "PER_BASIS_INVALID" && f.Permanent {
		return true
	}
	if t.local == nil || t.closing.Cause != "PER_DEPENDENCY" || t.entryIssue() != "PER_ARRIVAL" {
		return false
	}
	// 已到、报到争议或未知状态均不能按未到确认。
	state := t.local.proofRow.State
	if state == "PENDING" {
		state = "ABSENT"
	}
	return state == "ABSENT"
}

// issuedAbsence 正式单由本次签署明确未到，另在原单锁内排除全部报到、争议及号尽。
func (t *entryExecution) issuedAbsence() bool {
	return t.gate.Frozen && t.local != nil && t.local.issued != nil && t.registered.Inspection == nil &&
		t.closing.Cause == "PER_DEPENDENCY" && t.entryIssue() == "PER_ARRIVAL"
}

// checkExhaustion 仅已核尽且本人确需新号时，须走独立核实终止。
func (t *entryExecution) checkExhaustion() error {
	d := t.registered.Docket
	_, err := t.Tx.HcmPerSeries.Query().Where(s.TenantID(d.TenantID), s.CompanyKey(d.CompanyKey),
		s.State("EXHAUSTED"), s.VerifiedMax(perstore.StaffLimit)).ForShare().OnlyID(t.ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if d.PersonID == nil {
		return ErrConflict
	}
	// 复用发号时的人员根及别名核对，只查公司主号是否存在，不向查验人披露原工作。
	x := staffSource{approvalTicket: t.approvalTicket, q: &perstore.StaffLookup{}}
	if err = x.identities(d); err != nil {
		return err
	}
	return x.retainedNumber(d, t.registered.Instruction)
}

// retainedNumber 本人仍在使用的公司主号须指向同公司永久号主，别号或仅有认领历史均不算。
func (x *staffSource) retainedNumber(d *ent.HcmPerDocket, v *ent.HcmPerInstruction) error {
	day := v.EffectiveDay
	main, err := x.Tx.HcmPerStaffUse.Query().Where(u.TenantID(d.TenantID), u.CompanyKey(d.CompanyKey), u.PersonID(*d.PersonID),
		u.Role("COMPANY"), u.ReplacedByIsNil(), u.ValidFromLTE(day), u.Or(u.ValidUntilIsNil(), u.ValidUntilGT(day))).ForShare().Only(x.ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	// 永久号主可能仍保留合并前的本人键。
	ok, err := x.Tx.HcmPerStaffOwner.Query().Where(o.TenantID(d.TenantID), o.CompanyKey(d.CompanyKey),
		o.ID(main.OwnerID), o.SubjectKeyIn(x.subjects...)).Exist(x.ctx)
	if err == nil && !ok {
		return ErrConflict
	}
	return err
}

// recordNoShow 未到决定与不可变事实同事务保存，不伪造实际报到日。
func (t *entryExecution) recordNoShow(cmd *ent.HcmCommand) error {
	r, m := t.row, t.registered.Actor
	return t.Tx.HcmPerArrival.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(r.ID).SetCaseID(r.CaseID).
		SetMemberID(int64(m.MemberID)).SetBindingID(m.BindingID).SetActorKey(m.PersonKey).SetCommandID(cmd.ID).
		SetKind("NO_SHOW").SetReasonRef(t.closing.ReasonID).SetEpisodeKey(orgDigest(r.CaseID, "NO_SHOW")).SetFactNo(1).
		SetProofRef(t.proof).SetBasisDigest(t.closing.Basis).Exec(t.ctx)
}

// closureRecord 合法接受后封存原始说明，失败由命令事务整笔回滚。
func (t *entryExecution) closureRecord(req flow.Request, reason string) (*ent.HcmCommand, error) {
	cmd, err := t.workSession.record(req, t.revisionRef(), "COMPLETED")
	if err != nil || reason == "" {
		return cmd, err
	}
	t.closing.ReasonID, err = perstore.RecordReason(t.ctx, t.Tx, cmd, reason)
	return cmd, err
}

// newDecision 不改写已办决定，关闭依据包含执行前态、有效代、阻碍与核实版本。
func (t *entryExecution) newDecision(cmd *ent.HcmCommand, kind, state string) error {
	return t.decisionDraft(cmd, kind, state).Exec(t.ctx)
}

// decisionDraft 关闭身份取自本次核实，失效签署的版本和依据另按历史事实绑定。
func (t *entryExecution) decisionDraft(cmd *ent.HcmCommand, kind, state string) *ent.HcmPerDecisionCreate {
	r, x, v := t.row, t.registered, t.registered.Instruction
	m := x.Actor
	u := t.Tx.HcmPerDecision.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(r.ID).
		SetMemberID(int64(m.MemberID)).SetBindingID(m.BindingID).SetActorKey(m.PersonKey).SetCommandID(cmd.ID).
		SetKind(kind).SetExecutionID(t.execution.ID).SetExecutionVersion(t.current.Version).SetInstructionGeneration(v.Generation).
		SetNillableBlockID(v.CurrentBlockID).SetState(state).SetReasonRef(t.closing.ReasonID).SetBasisDigest(t.closing.Basis).SetEvidenceRef(t.proof)
	if state != "WAITING" {
		u.SetDecidedAt(t.Now)
	}
	return u
}

// confirmDecision 原提出与独立复核各自保留真实身份。
func (t *entryExecution) confirmDecision(cmd *ent.HcmCommand) error {
	x, old := t.registered.Actor, t.closing.Waiting
	return t.Tx.HcmPerDecision.UpdateOne(old).Where(d.State("WAITING"), d.Version(old.Version), d.ExecutionVersion(t.current.Version),
		d.InstructionGeneration(t.registered.Instruction.Generation), d.BasisDigest(t.closing.Basis)).
		SetCheckMemberID(int64(x.MemberID)).SetCheckBindingID(x.BindingID).SetCheckActorKey(x.PersonKey).SetCheckCommandID(cmd.ID).
		SetState("COMPLETED").SetEvidenceRef(t.proof).SetDecidedAt(t.Now).SetUpdatedAt(t.Now).AddVersion(1).Exec(t.ctx)
}

// expireCancellations 已取得执行权或已受阻时关闭全部未决取消，不丢失原申请。
func (t *entryExecution) expireCancellations() error {
	r := t.row
	return t.Tx.HcmPerDecision.Update().Where(d.TenantID(r.TenantID), d.BookID(r.BookID), d.RevisionID(r.ID), d.ExecutionID(t.execution.ID),
		d.Kind("CANCEL"), d.State("WAITING")).SetState("INVALID").SetUpdatedAt(t.Now).SetDecidedAt(t.Now).AddVersion(1).Exec(t.ctx)
}

// rejectSignature 不复活旧签署。先落失效和事件，再由外层响应冲突。
func (t *entryExecution) rejectSignature(q *api.PersonnelApprovalAction, req flow.Request) (*api.PersonnelApprovalReceipt, error) {
	term := q.Action == "TERMINATE"
	cancel := q.Action == "CONFIRM_CANCEL" && t.closing.Waiting != nil
	if !term && !cancel {
		return nil, ErrConflict
	}
	cmd, err := t.closureRecord(req, q.Reason)
	if err != nil {
		return nil, err
	}
	// 失效决定和证据同事务落库，外层在提交后返回冲突。
	if err = t.invalidateDecision(cmd, q); err != nil {
		return nil, err
	}
	if _, err = t.executionEvidence(cmd, "INVALID", cmd.ID, q.Proof); err != nil {
		return nil, err
	}
	t.rejected = true
	_, err = t.log(cmd, caseRef(t.record.ID), workLog{Revision: t.Value.Number, Before: t.current.Version, After: t.current.Version, Reason: "INVALID", ReasonDigest: q.Proof, Receipt: "INVALID"})
	return nil, err
}

// invalidateDecision 旧终止签署独立留证，过期二签不得改变恢复后重新提出的取消。
func (t *entryExecution) invalidateDecision(cmd *ent.HcmCommand, q *api.PersonnelApprovalAction) error {
	if q.Action == "TERMINATE" {
		return t.invalidTermination(cmd, q)
	}
	if !t.validVersion(q) {
		return nil
	}
	// 失配的证明不能指认当前首签。只有独立复核确已失权时才退掉该申请。
	old := t.closing.Waiting
	var review flow.PersonnelExecutionReview
	t.cancellationActors(&review, old)
	if t.proof != q.Proof && review.ProposerAuthorized {
		return nil
	}
	return t.Tx.HcmPerDecision.UpdateOne(old).Where(d.State("WAITING"), d.Version(old.Version), d.ExecutionID(t.execution.ID),
		d.ExecutionVersion(t.current.Version), d.InstructionGeneration(t.registered.Instruction.Generation)).
		SetState("INVALID").SetUpdatedAt(t.Now).SetDecidedAt(t.Now).AddVersion(1).Exec(t.ctx)
}

// checkClosureReplay 取消决定的命令号属于首签，复核拒绝须按二签命令所留证据回读。
func (t *entryExecution) checkClosureReplay(cmd *ent.HcmCommand) error {
	if t.owners == nil {
		return nil
	}
	var invalid bool
	var err error
	r := t.row
	// 同一命令的失效证据和原决定均限于本企业及选定账套。
	if cmd.ActionCode == "PER_CONFIRM_CANCEL" {
		invalid, err = t.Tx.HcmPerEvidence.Query().Where(ev.TenantID(r.TenantID), ev.BookID(r.BookID), ev.RevisionID(r.ID),
			ev.CommandID(cmd.ID), ev.Edition(cmd.ID), ev.EventKeyHasPrefix("INVALID-")).Exist(t.ctx)
	} else {
		invalid, err = t.Tx.HcmPerDecision.Query().Where(d.TenantID(r.TenantID), d.BookID(r.BookID), d.CommandID(cmd.ID), d.State("INVALID")).Exist(t.ctx)
	}
	if invalid {
		return ErrConflict
	}
	return err
}

// recordBlock 先关未决取消，再记录本版受阻的核准来源、交集和旧尝试。
func (t *entryExecution) recordBlock(cmd *ent.HcmCommand, next flow.Execution) error {
	if err := t.expireCancellations(); err != nil {
		return err
	}
	c := t.closing
	raw, err := json.Marshal(map[string]any{"prior": t.current.State, "state": next.State, "issue": next.IssueCode, "generation": t.registered.Instruction.Generation,
		"from": c.Periods.From, "until": c.Periods.Until, "companies": c.Periods.Companies, "locks": c.Periods.Locks, "last": c.Last, "cancelled": c.Waiting != nil, "input": t.current.Identity.InputDigest})
	if err != nil {
		return err
	}
	// 按新执行版本追加原始依据，随后只移动当前指针。
	ev := perstore.ExecutionEvidence{Kind: "BLOCK", Edition: next.Version, Digest: c.Basis, Basis: json.RawMessage(raw)}
	proof, err := t.registered.Evidence(t.ctx, t.Tx, cmd, ev)
	if err != nil {
		return err
	}
	return t.registered.SetBlock(t.ctx, t.Tx, proof.ID)
}

// invalidTermination 恢复后只保留旧版签署，不得复活已经解除的受阻指针。
func (t *entryExecution) invalidTermination(cmd *ent.HcmCommand, q *api.PersonnelApprovalAction) error {
	version, err := strconv.ParseInt(q.ExecutionVersion, 10, 64)
	if err != nil || version <= 0 || version > t.current.Version {
		return ErrConflict
	}
	block, err := t.registered.BlockAt(t.ctx, t.Tx, version)
	// 从未受阻的版本不能生成终止决定。
	if ent.IsNotFound(err) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	return t.decisionDraft(cmd, "TERMINATE", "INVALID").SetExecutionVersion(version).
		SetBlockID(block.ID).SetBasisDigest(block.Digest).SetEvidenceRef(q.Proof).Exec(t.ctx)
}
