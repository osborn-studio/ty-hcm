// 人事执行的指令版本和尝试凭据独立保存，原执行由平台终审建立。
package perstore

import (
	"context"
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrivalcheck"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	"go-wind-admin/app/admin/service/internal/flow"
	"time"
)

// ExecutionRecord 属于一次持锁核查，不能复用于后续命令。
type ExecutionRecord struct {
	Row          *ent.HcmExecution       // 平台唯一执行。
	Docket       *ent.HcmPerDocket       // 当前原单。
	Instruction  *ent.HcmPerInstruction  // 唯一尚未封止的指令代。
	Inspection   *ent.HcmPerArrival      // 实际亲验人及原始凭据。
	Confirmation *ent.HcmPerArrivalCheck // 对应查验的当前确认。
	Actor        flow.Actor              // 当前办理人。
	At           time.Time               // 本次命令时间。
}

// OpenInstruction 随批准写入第一代，指令依据和尝试号均从服务端产生。
func (s *ExecutionRecord) OpenInstruction(ctx context.Context, tx *ent.Tx, day time.Time, digest string) error {
	e := s.Row
	if e.State != "READY" || e.AttemptNo != 0 || e.RevisionID != s.Docket.RevisionID || day.IsZero() {
		return flow.ErrConflict
	}
	return tx.HcmPerInstruction.Create().SetTenantID(e.TenantID).SetBookID(e.BookID).SetExecutionID(e.ID).SetGeneration(1).
		SetEffectiveDay(day).SetDueAt(e.DueAt).SetInputDigest(e.InputDigest).SetBasisDigest(digest).Exec(ctx)
}

// ReadInstruction 查有且仅有一个有效代，已封指令只能按命令读历史回执。
func (s *ExecutionRecord) ReadInstruction(ctx context.Context, tx *ent.Tx) error {
	e := s.Row
	row, err := tx.HcmPerInstruction.Query().Where(i.TenantID(e.TenantID), i.BookID(e.BookID), i.ExecutionID(e.ID), i.SealedAtIsNil()).Only(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return flow.ErrConflict
	}
	if err != nil {
		return err
	}
	if row.InputDigest != e.InputDigest || row.Generation < 1 || (row.CurrentBlockID != nil) != (e.State == "BLOCKED") {
		return flow.ErrConflict
	}
	s.Instruction = row
	return nil
}

// Arrival 从平台确认资料中复核原执行、当前原单、亲验版本与真实日期。
func (s *ExecutionRecord) Arrival(ctx context.Context, tx *ent.Tx) error {
	e := s.Row
	v, err := tx.HcmPerArrivalCheck.Query().Where(c.TenantID(e.TenantID), c.BookID(e.BookID), c.RevisionID(e.RevisionID), c.CaseID(s.Docket.CaseID), c.EntryExecID(e.ID)).
		Order(ent.Desc(c.FieldID)).First(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// 保留最新确认状态，尚未核实不加载亲验事实。
	s.Confirmation = v
	if v.State != "CONFIRMED" || v.InspectionID == nil {
		return nil
	}
	return s.readInspection(ctx, tx)
}

// readInspection 报到和亲验必须是同一原单的两条有序事实。
func (s *ExecutionRecord) readInspection(ctx context.Context, tx *ent.Tx) error {
	e, v := s.Row, s.Confirmation
	rows, err := tx.HcmPerArrival.Query().Where(a.TenantID(e.TenantID), a.BookID(e.BookID), a.CaseID(s.Docket.CaseID),
		a.RevisionID(e.RevisionID), a.IDIn(v.ArrivalID, *v.InspectionID)).Order(ent.Asc(a.FieldFactNo)).All(ctx)
	if err != nil {
		return err
	}
	if len(rows) != 2 || !s.confirmed(rows[0], rows[1]) {
		return flow.ErrConflict
	}
	s.Inspection = rows[1]
	return nil
}

// confirmed 同一次报到的不同事实相互印证，亲验不得早于实际报到。
func (s *ExecutionRecord) confirmed(first, last *ent.HcmPerArrival) bool {
	v := s.Confirmation
	return first.ID == v.ArrivalID && last.ID == *v.InspectionID && s.sameVisit(first, last)
}

// RecheckPair 按期到岗的未派发受阻单只核对现有事实，不能在恢复时签发执行确认。
func (s *ExecutionRecord) RecheckPair(report, visit *ent.HcmPerArrival) bool {
	return report != nil && visit != nil && s.newInspection(visit) && s.sameVisit(report, visit)
}

// sameVisit 首次确认和已确认回读核对同一报到和当代生效日。
func (s *ExecutionRecord) sameVisit(first, last *ent.HcmPerArrival) bool {
	return first.Kind == "REPORT" && last.Kind == "INSPECT" && first.FactNo < last.FactNo &&
		first.EpisodeKey == last.EpisodeKey && last.PriorID != nil && *last.PriorID == first.ID && last.InspectedAt != nil && !last.InspectedAt.After(s.At) &&
		first.ActualDay != nil && last.ActualDay != nil && first.ActualDay.Equal(*last.ActualDay) && last.ActualDay.Equal(s.Instruction.EffectiveDay) &&
		first.ProofRef != "" && last.ProofRef != "" && last.BasisDigest != ""
}

// PendingVisit 仅在原指令首次确认时读取最新亲验，已作废的签名不能复用。
func (s *ExecutionRecord) PendingVisit(ctx context.Context, tx *ent.Tx) error {
	e, previous := s.Row, s.Confirmation
	if e.State != "READY" || e.AttemptNo != 0 || previous != nil && previous.State != "INVALID" {
		return flow.ErrConflict
	}
	// 未核清的异议阻断首次确认，即使已有有效亲验也不放行。
	if err := s.arrivalIssues(ctx, tx); err != nil {
		return err
	}
	last, err := s.latestVisit(ctx, tx)
	if err != nil {
		return err
	}
	// 查验的唯一前件必须是本次实际报到，按关联键查原版。
	report, err := tx.HcmPerArrival.Query().Where(a.TenantID(e.TenantID), a.BookID(e.BookID), a.CaseID(s.Docket.CaseID),
		a.RevisionID(e.RevisionID), a.ID(*last.PriorID)).Only(ctx)
	if ent.IsNotFound(err) || err == nil && !s.sameVisit(report, last) {
		return flow.ErrConflict
	}
	s.Inspection = last
	return err
}

// latestVisit 只在报到和亲验事实中取最新一条，消息、异议和核实行不冒充亲验。
func (s *ExecutionRecord) latestVisit(ctx context.Context, tx *ent.Tx) (*ent.HcmPerArrival, error) {
	e := s.Row
	last, err := tx.HcmPerArrival.Query().Where(a.TenantID(e.TenantID), a.BookID(e.BookID), a.CaseID(s.Docket.CaseID),
		a.RevisionID(e.RevisionID), a.KindIn("REPORT", "INSPECT")).Order(ent.Desc(a.FieldFactNo), ent.Desc(a.FieldID)).First(ctx)
	if ent.IsNotFound(err) || err == nil && !s.newInspection(last) {
		return nil, flow.ErrConflict
	}
	return last, err
}

// newInspection 重签应晚于原尝试作废，且仍引用同一报到。
func (s *ExecutionRecord) newInspection(row *ent.HcmPerArrival) bool {
	if row.Kind != "INSPECT" || row.PriorID == nil || row.InspectedAt == nil || row.CreatedAt.After(s.At) {
		return false
	}
	old := s.Confirmation
	if old == nil {
		return true
	}
	if old.ArrivalID != *row.PriorID || row.InspectedAt.Before(old.CreatedAt) {
		return false
	}
	// 在审计划结束时只有报到未亲验，须有明确的实到锁定依据。
	if old.InspectionID == nil {
		var blocks []struct{ Code string }
		return old.State == "INVALID" && json.Unmarshal(old.Blocks, &blocks) == nil && len(blocks) > 0 && blocks[0].Code == "PER_PERIOD_LOCK"
	}
	return *old.InspectionID != row.ID
}

// ExecutionEvidence 锁内记录原始身份、原因和状态，尝试与回执分别关联同一批准。
type ExecutionEvidence struct {
	Kind    string // 事实类别。
	Edition int64  // 对应执行版本或本次命令主键。
	Digest  string // 受控依据摘要。
	Basis   any    // 不含原件正文的结构化核查记录。
}

// Evidence 证据键区分投递、结果和处置，未知回查不覆盖原尝试。
func (s *ExecutionRecord) Evidence(ctx context.Context, tx *ent.Tx, cmd *ent.HcmCommand, v ExecutionEvidence) (*ent.HcmPerEvidence, error) {
	raw, err := json.Marshal(v.Basis)
	if err != nil {
		return nil, err
	}
	e, m := s.Row, s.Actor
	key := s.event(v.Kind)
	return tx.HcmPerEvidence.Create().SetTenantID(e.TenantID).SetBookID(e.BookID).SetRevisionID(e.RevisionID).SetCommandID(cmd.ID).
		SetMemberID(int64(m.MemberID)).SetBindingID(m.BindingID).SetActorKey(m.PersonKey).
		SetEventKey(key).SetEdition(v.Edition).SetDigest(v.Digest).SetBasis(raw).Save(ctx)
}

// ReceiptEdition 回执版号沿用命令号。后台按原命令再次核对时，这个号可能已被上一次的未知结果用掉，就接在最后一份后面。
func (s *ExecutionRecord) ReceiptEdition(ctx context.Context, tx *ent.Tx, cmd int64) (int64, error) {
	r := s.Row
	last, err := tx.HcmPerEvidence.Query().Where(e.TenantID(r.TenantID), e.BookID(r.BookID), e.RevisionID(r.RevisionID), e.EventKey(s.event("RECEIPT"))).
		Order(ent.Desc(e.FieldEdition)).Select(e.FieldEdition).First(ctx)
	if ent.IsNotFound(err) {
		return cmd, nil
	}
	if err != nil {
		return 0, err
	}
	return max(cmd, last.Edition+1), nil
}

// Seal 封住本代并保留曾经的阻碍证据记录。
func (s *ExecutionRecord) Seal(ctx context.Context, tx *ent.Tx) error {
	v := s.Instruction
	return tx.HcmPerInstruction.UpdateOne(v).Where(i.Version(v.Version), i.Generation(v.Generation), i.SealedAtIsNil()).
		SetSealedAt(s.At).SetUpdatedAt(s.At).AddVersion(1).Exec(ctx)
}
