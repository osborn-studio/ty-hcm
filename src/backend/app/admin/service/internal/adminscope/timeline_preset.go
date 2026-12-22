// 管理时段的企业与预设核验：企业和受保护预设均须在核验时刻可用。
package adminscope

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
)

// loadTenant 读取本企业，启用、未删除且尚未到期时才继续读取管理证据。
func (t *timeline) loadTenant(ctx context.Context) (bool, error) {
	q := t.db.Tenant.Query().Where(tenant.IDEQ(t.tenantID), tenant.StatusEQ(tenant.StatusOn), tenant.DeletedAtIsNil()).Limit(2)
	row, err := q.Only(ctx)
	// 企业缺失、不唯一或读取失败都不产生覆盖。
	if err != nil {
		return true, tenantError(err)
	}
	// 到期时刻本身已不属于有效覆盖。
	if row.ExpiredAt != nil && !t.at.Before(*row.ExpiredAt) {
		return true, nil
	}
	t.tenant = row
	return false, nil
}

// tenantError 把明确不存在或歧义视为无覆盖，其余读取故障原样返回。
func tenantError(err error) error {
	// 无有效企业是正常空结果，不是依赖故障。
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil
	}
	return err
}

// loadProfile 核验角色扩展确为本企业启用、未归档的 PRESET。
func (t *timeline) loadProfile(ctx context.Context) (bool, error) {
	q := t.db.HcmRoleProfile.Query().Where(hcmroleprofile.IDEQ(int64(t.role)),
		hcmroleprofile.TenantIDEQ(int64(t.tenantID)), hcmroleprofile.KindEQ("PRESET"),
		hcmroleprofile.StateEQ("ENABLED"), hcmroleprofile.ArchivedAtIsNil())
	// 预设扩展是唯一身份依据，缺失时不能沿用平台角色放权。
	ok, err := q.Exist(ctx)
	return !ok, err
}
