// 目录读取前落实已到期的组织版本，事务内二次校验跨午夜的写入。
package directory

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/orgmapping"
)

// syncTree 不向原始独立目录引入企业开通依赖。
func (s *Store) syncTree(ctx context.Context, id uint32, managed bool) error {
	if !managed {
		return nil
	}
	return orgProjectionError(orgactivation.SyncChecked(ctx, s.db, id, checkExternal))
}

// checkReservations 与原岗位、用户写入共用事务，保证审批后不会新增跨停用日的长期关联。
func (c *command) checkReservations(ctx context.Context, tx *ent.Tx) error {
	if c.op.BookID <= 0 || c.kind != "position" && c.kind != "user" {
		return nil
	}
	return orgProjectionError(orgactivation.CheckLinks(ctx, tx.Client(), c.op.TenantID))
}

// orgProjectionError 隐藏未获权企业与账套详情。
func orgProjectionError(err error) error {
	switch {
	case errors.Is(err, orgactivation.ErrConflict), errors.Is(err, orgmapping.ErrConflict):
		return ErrConflict
	case errors.Is(err, orgactivation.ErrInUse):
		return ErrInUse
	default:
		return err
	}
}

// checkExternal 投影时必须能复核受控来源，删除文件不能当作清空引用。
func checkExternal(tenant uint32, days map[uint32]string) error {
	s, err := readOrgSource(tenant)
	if err != nil || !s.completeFacts() {
		return ErrConflict
	}
	if s.inUse(days) {
		return ErrInUse
	}
	return nil
}

// inUse 已锁定核算引用、当期任职、预约岗位及成本在同一个日历下检查。
func (s *orgSource) inUse(days map[uint32]string) bool {
	match := func(tenant, id uint32, p orgfacts.Period) bool {
		day, ok := days[id]
		return tenant == s.TenantID && ok && (p.Until == "" || p.Until > day)
	}
	for _, r := range s.Facts.Assignments {
		if match(r.TenantID, r.OrgID, r.Period) {
			return true
		}
	}
	for _, r := range s.Facts.References {
		if match(r.TenantID, r.OrgID, r.Period) {
			return true
		}
	}
	return s.payrollUse(match)
}

// payrollUse 仅检查已核准的核算和分摊，不触发新的薪酬计算。
func (s *orgSource) payrollUse(match func(uint32, uint32, orgfacts.Period) bool) bool {
	for _, r := range s.Facts.Costs {
		if match(r.TenantID, r.OrgID, r.Period) {
			return true
		}
	}
	for _, r := range s.Facts.Postings {
		if match(r.TenantID, r.OrgID, r.Period) {
			return true
		}
	}
	return false
}
