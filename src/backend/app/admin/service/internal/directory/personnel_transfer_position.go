// 岗位和人事任职共用目录写锁及提交边界。
package directory

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"time"
)

// init 只扩展岗位写入，保留平台原有授权、字段合并及引用检查。
func init() { writers["position"] = savePersonnelPosition }

// savePersonnelPosition 先按平台规则验证更新，引用冲突由外层事务整体回滚。
func savePersonnelPosition(ctx context.Context, tx *ent.Tx, op *Operation) (uint32, error) {
	if op.ID == 0 || (!op.Has("status") && !op.Has("orgUnitId") && !op.Has("code")) {
		return savePosition(ctx, tx, op)
	}
	old, err := positionBefore(ctx, tx, op)
	if err != nil {
		return 0, err
	}
	id, err := savePosition(ctx, tx, op)
	if err != nil {
		return 0, err
	}
	// 只核对会使原岗位失效的修改。
	d := op.Data
	if op.Has("status") && d.Status == "OFF" || op.Has("orgUnitId") && d.OrgUnitId != old.OrgUnitId || op.Has("code") && d.Code != old.Code {
		x := personnelImpact{tx: tx, tenant: int64(op.TenantID), units: []int64{int64(old.OrgUnitId)}, position: old.Code}
		return id, x.positionImpact(ctx, op)
	}
	return id, nil
}

// positionDay 已开通企业用业务时区，未开通企业保留原目录行为。
func (x personnelImpact) positionDay(ctx context.Context, at time.Time) error {
	p, err := x.tx.HcmProvision.Query().Where(hcmprovision.TenantID(x.tenant), hcmprovision.State("ACTIVE")).Only(ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// 独立编辑时在锁内取得当前时间。
	if at.IsZero() {
		at = time.Now()
	}
	day, err := orgclock.Day(at, p.TimeZone)
	if err != nil {
		return ErrConflict
	}
	return CheckPersonnelChange(ctx, x.tx, PersonnelChange{Tenant: x.tenant, Units: x.units, Position: x.position, Day: day})
}
