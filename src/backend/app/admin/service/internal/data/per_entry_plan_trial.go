// 改期时一起核准的试用期结束日只在改期落实后采用，原批准安排不改写。
package data

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryPlanTrial 取原单最近一次落实的改期所定试用期结束日。没有改过期，或原来就没有试用期的，返回空。
func EntryPlanTrial(ctx context.Context, db *ent.Client, d *ent.HcmPerDocket) (string, error) {
	v, err := latestAmendment(ctx, db, d)
	if v == nil || err != nil {
		return "", err
	}
	// 改期单须已落实，并与指令的核准依据相符。
	run, err := db.HcmExecution.Query().Where(e.TenantID(d.TenantID), e.BookID(d.BookID), e.ID(*v.AmendID), e.State("APPLIED"),
		e.InputDigest(v.BasisDigest)).Only(ctx)
	if err != nil {
		return "", roles.ErrConflict
	}
	return planTrial(ctx, db, run, v)
}

// latestAmendment 每次改期都带上当时有效的试用期结束日，只看最新一代。没有改过期时返回空。
func latestAmendment(ctx context.Context, db *ent.Client, d *ent.HcmPerDocket) (*ent.HcmPerInstruction, error) {
	ids, err := db.HcmExecution.Query().Where(e.TenantID(d.TenantID), e.BookID(d.BookID), e.RevisionID(d.RevisionID)).IDs(ctx)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	v, err := db.HcmPerInstruction.Query().Where(i.TenantID(d.TenantID), i.BookID(d.BookID), i.ExecutionIDIn(ids...), i.AmendIDNotNil(),
		i.GenerationGT(1)).Order(ent.Desc(i.FieldGeneration)).First(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	return v, err
}

// planTrial 从已批准的改期修订读取，业务日必须与指令一致。
func planTrial(ctx context.Context, db *ent.Client, run *ent.HcmExecution, v *ent.HcmPerInstruction) (string, error) {
	rev, err := db.HcmRevision.Query().Where(r.TenantID(run.TenantID), r.BookID(run.BookID), r.ID(run.RevisionID), r.ApprovalState("APPROVED"),
		r.BusinessDate(v.EffectiveDay)).Only(ctx)
	if err != nil {
		return "", roles.ErrConflict
	}
	var body struct {
		DateTrial string // 改期单冻结的试用期结束日
	}
	if json.Unmarshal(rev.Payload, &body) != nil {
		return "", roles.ErrConflict
	}
	return body.DateTrial, nil
}
