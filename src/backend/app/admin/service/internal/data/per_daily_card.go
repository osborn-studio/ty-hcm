// 详情以现行资料版及该工作独立用途为准，核准换卡后旧版不可回退。
package data

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DailyCard 限定本企业、本人员和获准工作的现行工资卡。
func (r SecretRepo) DailyCard(ctx context.Context, tx *ent.Tx, j *ent.HcmPerEmployment) ([]byte, error) {
	v, err := tx.HcmPerProfile.Query().Where(p.TenantID(j.TenantID), p.PersonID(j.PersonID), p.FieldCode("CARD"), p.ActiveUntilIsNil()).ForShare().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil || v.SecretID == nil {
		return nil, roles.ErrConflict
	}
	row, err := tx.HcmPerSecret.Query().Where(s.ID(*v.SecretID), s.TenantID(j.TenantID), s.PersonID(j.PersonID), s.Item("CARD"), s.PurgedAtIsNil(), s.EraseState("OPEN"), s.CipherNotNil()).ForShare().Only(ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	// 同一份卡的其他工作用途即使可用，也不能替代本次授权。
	q := SecretRead{Ref: reference(row), Book: j.OriginBookID, Scope: fmt.Sprintf("profile:%d:CARD", j.ID)}
	use, err := r.Uses.current(ctx, tx, q)
	if err != nil || !viewID(use.EmploymentID, j.ID) || !viewID(use.ProfileID, v.ID) || use.CompanyKey == nil || *use.CompanyKey != j.EmployerKey {
		return nil, roles.ErrForbidden
	}
	return r.Keys.verify(row)
}
