// 合拆审批只接受当前原单、锁内重新装载的事实和各业务方核查结果。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// ResolutionScope 把管理交接、跨流程冲突及资料复核固定在同一原单和两方工作。
type ResolutionScope struct {
	Case     int64                 // 本次原单
	Revision int64                 // 办理修订
	Kind     string                // 合并或拆回
	Facts    *data.ResolutionFacts // 原始工作、任职、交接和双方范围
}

// ResolutionGuards 原单管理和交接方须在传入的人员锁内核实，不得沿用页面判断。
type ResolutionGuards interface {
	RequireClear(context.Context, *ent.Tx, ResolutionScope) error
	RequireContinuity(context.Context, *ent.Tx, ResolutionScope) error
}

// resolutionGate 尚未核实和任一拒绝状态都不得取得办理计划。
type resolutionGate uint8

const (
	unresolvedPair  resolutionGate = iota // 尚未取得交接或在办核实
	clearPair                             // 双方均已核实
	conflictingPair                       // 在办冲突
	changedPair                           // 合并后发生新事实
)

// verifyPair 在缺工作或号主的报错前识别合并后新增的工作。
func (q *ResolutionApplication) verifyPair(t *approvalTicket, f *data.ResolutionFacts) error {
	k := &q.Check
	k.clearance = unresolvedPair
	if q.Guards == nil || q.Materials == nil {
		return data.ErrPERDependency
	}
	if err := k.splitChanges(t, f); err != nil || k.clearance == changedPair {
		return err
	}
	// 双方工作、号主和现有单据来自本地，其他在办和交接由相应业务方查证。
	if err := k.reconcileFacts(t, f); err != nil || k.clearance == conflictingPair {
		return err
	}
	scope := ResolutionScope{Case: t.record.ID, Revision: t.row.ID, Kind: k.Kind, Facts: f}
	if err := q.dependencies(t, scope); err != nil {
		return err
	}
	k.clearance = clearPair
	return nil
}

// splitChanges 新事实直接阻止拆回，不能由资料核准结果覆盖。
func (k *ResolutionReview) splitChanges(t *approvalTicket, f *data.ResolutionFacts) error {
	if k.Kind == "SPLIT" {
		req := data.SplitCheck{Case: t.record, History: k.History, PriorID: k.Prior[0].RevisionID}
		ok, err := f.Unchanged(t.ctx, t.Tx, req)
		if !ok || err != nil {
			k.clearance = changedPair
			return err
		}
	}
	return nil
}

// dependencies 资料方逐项比对凭据、双方授权和历史去向，不能用可选回调跳过。
func (q *ResolutionApplication) dependencies(t *approvalTicket, s ResolutionScope) error {
	if err := q.Guards.RequireClear(t.ctx, t.Tx, s); err != nil {
		return err
	}
	if err := q.Guards.RequireContinuity(t.ctx, t.Tx, s); err != nil {
		return err
	}
	if len(q.Raw) > 0 && q.Check.needsProof() && q.Compare == nil && q.markers == nil {
		return data.ErrPERDependency
	}
	return q.Materials(t.ctx, t.Tx, s, q.Check)
}

// executionResult 已批准时，回查、保留及旧尝试封止都必须有当前执行依据。
func (k *ResolutionReview) executionResult(t *approvalTicket) error {
	k.Result, k.Closed = "", false
	if k.Step != "APPROVED" {
		return nil
	}
	row, err := t.Tx.HcmExecution.Query().Where(e.TenantID(k.Tenant), e.BookID(k.Book), e.RevisionID(t.row.ID)).ForUpdate().Only(t.ctx)
	if err != nil {
		return err
	}
	// 结果未明只查回执，已成功不再尝试执行。
	switch row.State {
	case "CHECKING":
		k.Result = "UNKNOWN"
	case "APPLIED":
		k.Result = "APPLIED"
	case "READY":
		k.Result = "PENDING"
	case "BLOCKED":
		return k.verifyClosure(t, row)
	}
	return nil
}

// verifyClosure 使用原流程校验每次投递和未生效回执，缺证据时不发起关闭。
func (k *ResolutionReview) verifyClosure(t *approvalTicket, row *ent.HcmExecution) error {
	rec := perstore.ExecutionRecord{Row: row, Docket: t.owners.docket, At: k.At}
	if err := rec.ReadInstruction(t.ctx, t.Tx); err != nil {
		return err
	}
	if err := rec.ReviewClosure(t.ctx, t.Tx, &perstore.Closure{}); err != nil {
		return err
	}
	k.Result, k.Closed = "NOT_APPLIED", true
	return nil
}
