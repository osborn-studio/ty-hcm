// 组织预览只展示当前账套受影响的在办摘要，不暴露员工资料。
package directory

import (
	"context"
	"errors"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/orgperiod"
)

// explainImpact 不替代真实提交校验或其他类型的组织错误。
func (x *orgRequest) explainImpact(ctx context.Context, a *api.OrgApproval, err error) error {
	if !x.write && structural(a.Action) && errors.Is(err, ErrConflict) {
		return x.personnelWarning(ctx, a)
	}
	return err
}

// personnelWarning 仅在预览已被阻断时解释原因，写入沿用原校验。
func (x *orgRequest) personnelWarning(ctx context.Context, a *api.OrgApproval) error {
	view, err := orgperiod.At(x.rows, x.root, a.EffectiveOn)
	n := view[a.OrgId]
	if err != nil || n.Status != "ON" || n.ID == x.root || !validDestination(a, n, view) {
		return ErrConflict
	}
	var ids []int64
	for id := range x.impactedNodes(a, view) {
		ids = append(ids, int64(id))
	}
	scope := personnelImpact{tx: x.Tx, tenant: int64(x.Actor.TenantID), units: ids}
	// 仅汇总当前账号可见的受影响事项。
	notes, err := scope.pendingSummaries(ctx, x.Actor.BookID)
	if err != nil {
		return err
	}
	if len(notes) == 0 {
		return ErrConflict
	}
	review := &api.OrgReview{Approval: a, GuardVersion: x.Guard, Warnings: notes, Scheduled: a.EffectiveOn > x.today}
	x.decision = &api.OrgDecision{Review: review, Route: "BLOCKED", Issue: "请先处理受影响的人事单据，再调整组织"}
	return errOrgTrial
}

// pendingSummaries 仅列出本组织当前账套仍在办的业务种类和计划日，不读取姓名与原件。
func (x personnelImpact) pendingSummaries(ctx context.Context, book int64) ([]string, error) {
	rows, err := x.tx.HcmPerDocket.Query().Where(d.TenantID(x.tenant), d.BookID(book),
		d.Or(d.OrgIDIn(x.units...), d.OtherOrgIDIn(x.units...)),
		d.StageNotIn("COMPLETED", "CANCELLED", "APPLIED", "TERMINATED", "VOID", "CLOSED")).
		Order(d.ByID()).Select(d.FieldID, d.FieldTenantID, d.FieldBookID, d.FieldCaseID, d.FieldRevisionID,
		d.FieldKind, d.FieldEffectiveOn).All(ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	// 已核对入册的名单步骤仍停在核对，须按执行回执判断是否办结，与实际拦截口径一致。
	if rows, err = x.inProgress(ctx, rows, docketFinished); err != nil {
		return nil, err
	}
	return impactNotes(rows), nil
}

// impactNotes 按业务类型和日期区分单据，不暴露人员标识。
func impactNotes(rows []*ent.HcmPerDocket) []string {
	types := map[string]string{"ENTRY": "入职", "MOVE": "异动", "EXIT": "离职", "ENTRY_DATE": "入职改期"}
	var notes []string
	for i, row := range rows {
		kind := firstText(types[row.Kind], "人事")
		label := fmt.Sprintf("待核实%s单 %d", kind, i+1)
		// 尚未定日期的单据只写种类。
		if row.EffectiveOn != nil {
			label += " · 计划日期 " + row.EffectiveOn.Format("2006-01-02")
		}
		notes = append(notes, label)
	}
	return notes
}

// ErrPersonnelInUse 保留原有冲突判定，区分人事依赖和同名错误。
var ErrPersonnelInUse = fmt.Errorf("人事单据尚未核清: %w", ErrConflict)

// PersonnelImpactError 只带本组织本账套的非个人摘要，禁止拼接底层错误。
type PersonnelImpactError struct {
	Notes []string // 已按组织范围筛选的提示
}

// Error 不将单据摘要带入服务日志。
func (e *PersonnelImpactError) Error() string { return ErrPersonnelInUse.Error() }

// Unwrap 原目录调用者仍可按冲突处理。
func (e *PersonnelImpactError) Unwrap() error { return ErrPersonnelInUse }

// positionImpact 只有通过目录修改授权后才按选中账套取得单据摘要。
func (x personnelImpact) positionImpact(ctx context.Context, op *Operation) error {
	err := x.positionDay(ctx, op.At)
	if !errors.Is(err, ErrPersonnelInUse) || op.BookID <= 0 {
		return err
	}
	notes, readErr := x.pendingSummaries(ctx, op.BookID)
	if readErr != nil || len(notes) == 0 {
		return err
	}
	return &PersonnelImpactError{Notes: notes}
}
