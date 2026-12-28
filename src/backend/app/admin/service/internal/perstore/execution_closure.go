// 在证明未采用、尝试已关和原绑定仍可核实后，按本单本代写关闭决定。
package perstore

import (
	"context"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdecision"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	"go-wind-admin/app/admin/service/internal/flow"
)

// Closure 先还原旧尝试、实际采用和仍有效的取消申请，再由业务判定。
type Closure struct {
	ReplacementRevision int64               // 替代终审仅排除本次待批修订，普通处置必须为零。
	Parties             Parties             // 同一根下的原单和关联改动。
	Periods             ExecutionPeriods    // 当前业务时间实际交集。
	Waiting             *ent.HcmPerDecision // 提出人的原始签署。
	Block               *ent.HcmPerEvidence // 原受阻事实。
	Cause               string              // 服务端查实的障碍。
	Basis               string              // 本次核实的审批、授权和真正事由版本。
	Last                flow.Receipt        // 最后尝试的不可再投凭据。
	Permanent           bool                // 本次阻碍可独立认定为不可继续。
	ReasonID            int64               // 受控说明。
}

// ReviewClosure 实际已采用、关联改期未决或关闭决定互斥时不允许另关。
func (s *ExecutionRecord) ReviewClosure(ctx context.Context, tx *ent.Tx, v *Closure) error {
	r := s.Row
	used, err := tx.HcmPerEffect.Query().Where(f.TenantID(r.TenantID), f.Or(f.RevisionID(r.RevisionID), f.ExecutionID(r.ID))).Exist(ctx)
	if err != nil {
		return err
	}
	if used || r.ReceiptKey != nil || r.ResultRef != nil || r.TerminateCommandID != nil {
		return flow.ErrConflict
	}
	// 已生效、已有回执或正在终止的记录不再进入独立处置。
	v.Parties, err = LoadParties(ctx, tx, s.Docket)
	if err != nil {
		return err
	}
	if v.Parties.Unresolved && !v.Parties.onlyReplacement(s.Docket.RevisionID, v.ReplacementRevision) {
		return flow.ErrConflict
	}
	// 先验当前证据和取消状态，再核对已投递尝试是否全部封止。
	if err = s.closeContext(ctx, tx, v); err != nil {
		return err
	}
	return s.checkAttempts(ctx, tx, v)
}

// closeContext 同一修订仅可保留一条可确认的同代异动取消，阻碍必须能回查。
func (s *ExecutionRecord) closeContext(ctx context.Context, tx *ent.Tx, v *Closure) error {
	r := s.Row
	rows, err := tx.HcmPerDecision.Query().Where(d.TenantID(r.TenantID), d.BookID(r.BookID), d.RevisionID(r.RevisionID), d.State("WAITING")).All(ctx)
	if err != nil {
		return err
	}
	// 仅允许当前执行有一份待复核的取消。
	if len(rows) > 0 {
		if len(rows) > 1 || rows[0].Kind != "CANCEL" || rows[0].ExecutionID == nil || *rows[0].ExecutionID != r.ID {
			return flow.ErrConflict
		}
		v.Waiting = rows[0]
	}
	// 受阻证据须精确匹配执行版本，旧版本仅供追溯。
	if id := s.Instruction.CurrentBlockID; id != nil {
		v.Block, err = tx.HcmPerEvidence.Query().Where(e.TenantID(r.TenantID), e.BookID(r.BookID), e.ID(*id), e.RevisionID(r.RevisionID),
			e.EventKey(s.event("BLOCK")), e.Edition(r.Version)).Only(ctx)
	}
	return err
}

// event 事件键分隔每一执行和指令代，版号单独保存。
func (s *ExecutionRecord) event(kind string) string {
	return fmt.Sprintf("%s-%d-%d", kind, s.Row.ID, s.Instruction.Generation)
}

// checkAttempts 必须逐次核清投递及未办成的封止证明，不能从缺失回执推断失败。
func (s *ExecutionRecord) checkAttempts(ctx context.Context, tx *ent.Tx, v *Closure) error {
	r := s.Row
	rows, err := tx.HcmPerEvidence.Query().Where(e.TenantID(r.TenantID), e.BookID(r.BookID), e.RevisionID(r.RevisionID),
		e.EventKeyIn(s.event("ATTEMPT"), s.event("RECEIPT"))).Order(ent.Asc(e.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	return s.checkAttemptOrder(v, rows)
}

// checkAttemptOrder 每次投递序号必须连续，且上一次已取得明确回执。
func (s *ExecutionRecord) checkAttemptOrder(v *Closure, rows []*ent.HcmPerEvidence) error {
	// 历史必须自行连续，不能用本次待写回执填补前次封止缺口。
	pending := v.Last
	v.Last = flow.Receipt{}
	var count int32
	for _, row := range rows {
		if row.EventKey == s.event("ATTEMPT") {
			if row.Edition != int64(count)+1 || count > 0 && v.Last.AttemptNo != count {
				return flow.ErrConflict
			}
			count++
			continue
		}
		// 回执沿用已核对的尝试号，不允许先回执后投递。
		if err := s.readAttempt(v, row, count); err != nil {
			return err
		}
	}
	return s.finishAttempts(v, count, pending)
}

// finishAttempts 仅将本次核实的回执接到尚未封止的末次尝试。
func (s *ExecutionRecord) finishAttempts(v *Closure, count int32, pending flow.Receipt) error {
	if pending != (flow.Receipt{}) {
		if count == 0 || pending.AttemptNo != count || v.Last.AttemptNo == count {
			return flow.ErrConflict
		}
		// 处理方身份、封止及证据由执行判定对照原指令再次核实。
		v.Last = pending
	}
	// 执行行、尝试证据及末次回执必须指向同一次投递。
	if s.Row.AttemptNo != count || count != v.Last.AttemptNo {
		return flow.ErrConflict
	}
	return nil
}

// readAttempt 只接受完全匹配本指令的权威封止回执。
func (s *ExecutionRecord) readAttempt(v *Closure, row *ent.HcmPerEvidence, n int32) error {
	var body struct{ Result flow.Receipt } // 原尝试回执。
	if json.Unmarshal(row.Basis, &body) != nil || body.Result.AttemptNo != n || n == 0 {
		return flow.ErrConflict
	}
	x, k := body.Result, body.Result.Identity
	r := s.Row
	if k.InputDigest != r.InputDigest || k.InstructionKey != r.InstructionKey || k.HandlerCode != r.HandlerCode ||
		int64(k.TenantID) != r.TenantID || k.BookID != r.BookID || k.EffectKey != r.EffectKey {
		return flow.ErrConflict
	}
	// 未知结果留给原号回查，仅明确未生效且封止的回执可用于关闭。
	if x.Outcome == "UNKNOWN" {
		return nil
	}
	if x.Outcome != "NOT_APPLIED" || !x.Sealed || x.EvidenceRef == "" || x.ReceiptKey != "" || x.ResultRef != "" {
		return flow.ErrConflict
	}
	v.Last = x
	return nil
}

// SetBlock 将指令当前阻碍指向同代证据，解除时只清指针，不删历史。
func (s *ExecutionRecord) SetBlock(ctx context.Context, tx *ent.Tx, id int64) error {
	v := s.Instruction
	u := tx.HcmPerInstruction.UpdateOne(v).Where(i.Version(v.Version), i.Generation(v.Generation), i.SealedAtIsNil()).AddVersion(1).SetUpdatedAt(s.At)
	if id == 0 {
		u.ClearCurrentBlockID()
	} else {
		u.SetCurrentBlockID(id)
	}
	return u.Exec(ctx)
}

// BlockAt 按原执行版本回查本代受阻依据，恢复后当前指针已清空，不得改用新阻碍。
func (s *ExecutionRecord) BlockAt(ctx context.Context, tx *ent.Tx, version int64) (*ent.HcmPerEvidence, error) {
	r := s.Row
	return tx.HcmPerEvidence.Query().Where(e.TenantID(r.TenantID), e.BookID(r.BookID), e.RevisionID(r.RevisionID),
		e.EventKey(s.event("BLOCK")), e.Edition(version)).Only(ctx)
}
