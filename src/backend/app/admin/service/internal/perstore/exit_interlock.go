// 同一企业内按工作锁定有效截止及在途申请，不能依赖页面所见范围。
package perstore

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// LoadExitInterlock 在统一企业和原单锁内调用。仅关联单终审或续办可排除自身修订，其余传零。
func LoadExitInterlock(ctx context.Context, tx *ent.Tx, original *ent.HcmPerDocket, exceptRevision int64) (*ent.HcmPerExitCurrent, per.ExitInterlock, error) {
	var busy per.ExitInterlock
	if tx == nil || original == nil || original.Kind != "EXIT" || original.EmploymentID == nil || original.PersonID == nil || original.RevisionID <= 0 {
		return nil, busy, roles.ErrConflict
	}
	// 锁定具体工作后再读当前安排，首次批准尚无截止。
	cut, err := lockExitCut(ctx, tx, original)
	if err != nil {
		return nil, busy, err
	}
	rows, err := tx.HcmPerDocket.Query().Where(d.TenantID(original.TenantID), d.EmploymentID(*original.EmploymentID),
		d.RevisionIDNEQ(original.RevisionID), d.RevisionIDNEQ(exceptRevision), d.StageNotIn("SUBMIT", "DRAFT", "VOID", "RETURNED", "WITHDRAWN", "TERMINATED", "CANCELLED", "COMPLETED", "APPLIED", "CONFIRMED")).
		Order(ent.Asc(d.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, busy, err
	}
	return cut, exitBusy(rows), nil
}

// lockExitCut 已确认仅允许更正读取。不同账套、旧安排或执行待查不能混用。
func lockExitCut(ctx context.Context, tx *ent.Tx, o *ent.HcmPerDocket) (*ent.HcmPerExitCurrent, error) {
	_, err := tx.HcmPerEmployment.Query().Where(j.TenantID(o.TenantID), j.ID(*o.EmploymentID), j.PersonID(*o.PersonID), j.EmployerKey(o.CompanyKey)).ForUpdate().OnlyID(ctx)
	if err != nil {
		return nil, exitReadError(err)
	}
	cut, err := tx.HcmPerExitCurrent.Query().Where(c.TenantID(o.TenantID), c.EmploymentID(*o.EmploymentID), c.ClosedAtIsNil()).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, exitReadError(err)
	}
	return verifyExitCut(ctx, tx, o, cut)
}

// verifyExitCut 原执行状态独立于登记进度，结果不明时只能查证。
func verifyExitCut(ctx context.Context, tx *ent.Tx, o *ent.HcmPerDocket, cut *ent.HcmPerExitCurrent) (*ent.HcmPerExitCurrent, error) {
	if cut.BookID != o.BookID || cut.RevisionID != o.RevisionID || cut.State != "PENDING" && cut.State != "CONFIRMED" {
		return nil, roles.ErrConflict
	}
	execution, err := tx.HcmExecution.Query().Where(e.TenantID(o.TenantID), e.BookID(o.BookID), e.RevisionID(o.RevisionID)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, exitReadError(err)
	}
	if execution.InitiatorBindingID != cut.SubmitBindingID || !exitStateMatches(cut.State, execution.State) {
		return nil, roles.ErrConflict
	}
	return cut, nil
}

// exitStateMatches 未核清的尝试不能当成未办。
func exitStateMatches(cut, state string) bool {
	return cut == "PENDING" && (state == "READY" || state == "BLOCKED") || cut == "CONFIRMED" && state == "APPLIED"
}

// exitBusy 未识别的在办原单保守阻断，终态和未提交稿已在查库时排除。
func exitBusy(rows []*ent.HcmPerDocket) per.ExitInterlock {
	var busy per.ExitInterlock
	for _, row := range rows {
		busy.Unknown = busy.Unknown || row.Stage == "CHECKING" || row.Stage == "UNKNOWN"
		switch row.Kind {
		case "EXIT_DATE", "RESCHEDULE_EXIT", "CANCEL_EXIT":
			busy.Change = true
		case "EXIT_REPLACE":
			busy.Replacement = true
		case "EXIT_CONFIRM", "CONFIRM_EXIT":
			busy.Confirmation = true
			// 更正已确认的离职和恢复未办执行分开记录。
		case "RESTORE_EXIT", "RESTORE":
			busy.Correction = true
		case "EXIT_RESUME":
			busy.Restore = true
		default:
			busy.Unknown = true
		}
	}
	return busy
}
