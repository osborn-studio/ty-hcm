// 更正姓名只在正式采用时同步人员名册。查重重验按原档版本、姓名及根版本识别整组变化。
package data

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// applyName 仅提取已核准、同企业同人同项的新值，禁止从经办输入再取一份姓名。
func (a ProfileAdoption) applyName(ctx context.Context, tx *ent.Tx, value *ent.HcmPerSecret) error {
	if a.Keys == nil || a.Keys.tenant != a.Tenant {
		return ErrPERDependency
	}
	raw, err := a.Keys.verify(value)
	defer clear(raw)
	if err != nil {
		return err
	}
	name, ok := per.ProfileText(string(raw), 120)
	if !ok {
		return roles.ErrInvalid
	}
	// 人员版本随正式姓名变化，原核对组重查时按整组失效，送审前不动在用姓名。
	n, err := tx.HcmPerPerson.Update().Where(p.TenantID(a.Tenant), p.ID(a.Person), p.CanonicalIDIsNil(), p.State("ACTIVE")).
		SetDisplayName(name).SetUpdatedAt(a.At).AddVersion(1).Save(ctx)
	if err == nil && n != 1 {
		return roles.ErrConflict
	}
	return err
}
