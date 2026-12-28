// 在席位服务内向类型变更计划提供原始锁内账本，禁止上层推定可用量。
package data

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// RelationPlan 核对原有份额、差额和实际预留，提交时才可出现新增片。
func (q SeatOrder) RelationPlan(ctx context.Context, tx *ent.Tx, change per.RelationChange, jobs []per.SeatNeed) (per.RelationPlan, error) {
	limits, err := q.limits(ctx, tx)
	if err != nil {
		return per.RelationPlan{}, err
	}
	if _, err = q.Document.lock(ctx, tx); err != nil {
		return per.RelationPlan{}, err
	}
	ledger, err := q.ledger(ctx, tx)
	if err != nil {
		return per.RelationPlan{}, err
	}
	// 业务裁剪所得的逐岗期间必须与整单预占完全一致。
	p, err := change.Plan(jobs, limits, ledger.parts)
	if err != nil {
		return per.RelationPlan{}, err
	}
	if !q.matchesRelation(p) || !authorizedRelease(p, change) {
		return per.RelationPlan{}, orgfacts.ErrConflict
	}
	return p, nil
}

// matchesRelation 不能仅比岗位数，用同一组稳定段、日期和名额核验整单。
func (q SeatOrder) matchesRelation(p per.RelationPlan) bool {
	needs := make([]per.SeatNeed, 0, len(q.Jobs))
	for _, j := range q.Jobs {
		needs = append(needs, j.Need)
	}
	return slices.Equal(needs, p.Needs)
}

// authorizedRelease 仅允许退还明确选择免占且有受控原因的劳务岗位。
func authorizedRelease(plan per.RelationPlan, change per.RelationChange) bool {
	for _, part := range plan.Seats.Release {
		if change.Kind != "LABOR" || change.Exemptions[part.Job] == "" {
			return false
		}
	}
	return true
}
