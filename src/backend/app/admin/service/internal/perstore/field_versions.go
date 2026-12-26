// 批量读取资料权限公司版与单店版，始终使用调用方传入的数据库或事务。
package perstore

import (
	"context"
	"encoding/json/v2"

	"go-wind-admin/app/admin/service/internal/data/ent"
	fp "go-wind-admin/app/admin/service/internal/data/ent/hcmperfieldpolicy"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// FieldVersion 两个期望版本始终分别保留。Matrix 只表示当前生效的权限。
type FieldVersion struct {
	Company     int64           // 公司版号
	Store       int64           // 单店版号，未单独设置为零，恢复后保留恢复版号
	Independent bool            // 当前门店是否独立
	Matrix      per.FieldMatrix // 本次读取的只读矩阵
}

// FieldVersions 一次批量读取的现行版本，不得跨请求缓存。
type FieldVersions struct {
	rows map[string]map[int64]FieldVersion // 公司键下按平台组织号索引，零为公司
}

// LoadFieldVersions 调用方先按权限筛出公司。写入时须在企业锁内传 tx.Client() 重读。
func LoadFieldVersions(ctx context.Context, db *ent.Client, tenant int64, companies []string) (FieldVersions, error) {
	// 未指定企业或空集合都不能做无界查询。
	if db == nil || tenant <= 0 || len(companies) == 0 {
		return FieldVersions{}, flow.ErrInvalid
	}
	rows, err := db.HcmPerFieldPolicy.Query().Where(fp.TenantID(tenant), fp.CompanyKeyIn(companies...), fp.EndedAtIsNil()).All(ctx)
	if err != nil {
		return FieldVersions{}, err
	}
	result := FieldVersions{rows: map[string]map[int64]FieldVersion{}}
	// 只加载现行有效版本，坏数据绝不静默降级。
	for _, row := range rows {
		if err = result.index(row); err != nil {
			return FieldVersions{}, err
		}
	}
	return result, nil
}

// index 分离公司版和门店版，防止双命中或坏版覆盖。
func (v FieldVersions) index(row *ent.HcmPerFieldPolicy) error {
	key := row.CompanyKey
	if v.rows[key] == nil {
		v.rows[key] = map[int64]FieldVersion{}
	}
	// 公司版必须独立，门店才可恢复沿用。
	org := int64(0)
	item := FieldVersion{Company: row.Edition, Independent: row.Mode == "INDEPENDENT"}
	if row.OrgID != nil {
		org, item.Store, item.Company = *row.OrgID, row.Edition, 0
		if org <= 0 {
			return flow.ErrState
		}
	}
	// 不识别的设置方式或不完整的列均封闭。
	if _, exists := v.rows[key][org]; exists || row.Edition <= 0 || !item.Independent && (org == 0 || row.Mode != "INHERIT") ||
		json.Unmarshal(row.Matrix, &item.Matrix) != nil || !item.Matrix.Complete() {
		return flow.ErrState
	}
	v.rows[key][org] = item
	return nil
}

// Resolve 传已核公司及组织号，零指公司。缺少公司基线时返回 false，不授任何字段。
func (v FieldVersions) Resolve(company string, org int64) (FieldVersion, bool) {
	rows := v.rows[company]
	base, found := rows[0]
	if !found || org < 0 {
		return FieldVersion{}, false
	}
	// 公司本身或从未单设的门店使用公司版。
	store := rows[org]
	if org == 0 || !store.Independent {
		base.Store, base.Independent = store.Store, false
		return base, true
	}
	// 独立店仅带回公司版号用于复核，不叠加公司矩阵。
	store.Company = base.Company
	return store, true
}
