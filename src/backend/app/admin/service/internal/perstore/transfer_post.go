// 接收部门取自调动当日正式岗位，门店号不能代替部门号。
package perstore

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TransferPost 在企业锁内核对唯一有效的接收岗，已固定的地点和名额不能随配置漂移。
func (q Lookup) TransferPost(ctx context.Context, db *ent.Client, d *TransferTarget) (*ent.HcmPerPostVersion, error) {
	if d == nil || d.Company == "" || d.Position == "" {
		return nil, roles.ErrConflict
	}
	id, err := per.PlatformID(d.Store)
	if err != nil {
		return nil, roles.ErrConflict
	}
	// 同一岗位有重叠版本时，即使其中一条恰好符合旧依据也拒绝。
	r, err := q.currentRoster(db).Where(p.OrgID(int64(id)), p.CompanyKey(d.Company), p.EmployerKey(d.Company), p.PositionKey(d.Position)).Only(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, roles.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	if r.DepartmentID <= 0 || d.Quota != "" && r.QuotaKey != d.Quota || d.Worksite != "" && r.LocationKey != d.Worksite {
		return nil, roles.ErrConflict
	}
	return r, nil
}
