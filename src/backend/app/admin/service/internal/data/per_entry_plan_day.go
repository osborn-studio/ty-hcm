// 入职计划日只取原执行已落实的改期指令，不改写原批准资料和冻结时刻。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryPlanDays 按已获权的原执行批读改期结果，返回修订对应的当前计划日。
func EntryPlanDays(ctx context.Context, db *ent.Client, runs []*ent.HcmExecution) (map[int64]string, error) {
	if len(runs) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(runs))
	byID := make(map[int64]*ent.HcmExecution, len(runs))
	for _, run := range runs {
		ids = append(ids, run.ID)
		byID[run.ID] = run
	}
	// 只有改期落实才切代。已办结的最后一代也已封存，仍须展示最后一次落实的日期。
	rows, err := db.HcmPerInstruction.Query().Where(i.TenantID(runs[0].TenantID), i.BookID(runs[0].BookID),
		i.ExecutionIDIn(ids...), i.AmendIDNotNil(), i.GenerationGT(1)).
		Order(ent.Desc(i.FieldGeneration)).Select(i.FieldExecutionID, i.FieldEffectiveDay, i.FieldInputDigest, i.FieldSealedAt).All(ctx)
	if err != nil {
		return nil, err
	}
	return planDaysByRevision(rows, byID)
}

// planDaysByRevision 仅终态可读已封代，反复改期按最高代次取一次。
func planDaysByRevision(rows []*ent.HcmPerInstruction, runs map[int64]*ent.HcmExecution) (map[int64]string, error) {
	days := map[int64]string{}
	for _, row := range rows {
		run := runs[row.ExecutionID]
		if run == nil || run.InputDigest != row.InputDigest {
			return nil, roles.ErrConflict
		}
		if days[run.RevisionID] != "" {
			continue
		}
		// 未完成的执行不能从历史封代恢复日期。
		if row.SealedAt != nil && run.State != "APPLIED" && run.State != "TERMINATED" && run.State != "CANCELLED" {
			continue
		}
		days[run.RevisionID] = row.EffectiveDay.Format(time.DateOnly)
	}
	return days, nil
}

// amendedStart 本人只取当前入职修订的原执行，不按员工或姓名跨单寻找。
func (v SelfEntry) amendedStart(ctx context.Context, tx *ent.Tx) (string, error) {
	d := v.Row
	runs, err := tx.HcmExecution.Query().Where(e.TenantID(d.TenantID), e.BookID(d.BookID), e.RevisionID(d.RevisionID)).
		Select(e.FieldID, e.FieldTenantID, e.FieldBookID, e.FieldRevisionID, e.FieldState, e.FieldInputDigest).All(ctx)
	if err != nil || len(runs) == 0 {
		return "", err
	}
	days, err := EntryPlanDays(ctx, tx.Client(), runs)
	return days[d.RevisionID], err
}
