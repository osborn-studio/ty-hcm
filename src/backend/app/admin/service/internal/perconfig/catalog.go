// 部署权限目录核对只复用代码导出的动作清单与既有目录校验，不新增 HTTP 路由清单。
package perconfig

import (
	"slices"
	"sort"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// CatalogMissing 定位一个目录缺少或多出的动作，不含对象与人员资料。
type CatalogMissing struct {
	TenantID uint32 `json:"tenantId"` // 所属企业
	BookID   string `json:"bookId"`   // 所属账套
	Action   string `json:"action"`   // 人事动作
}

// CatalogCheckReport 汇总代码动作与部署目录的逐项核对结果。
type CatalogCheckReport struct {
	OK      bool             `json:"ok"`      // 所有目录覆盖全部人事动作
	Actions []string         `json:"actions"` // 本次核对的代码动作清单
	Missing []CatalogMissing `json:"missing"` // 部署目录缺少的动作
	Extra   []CatalogMissing `json:"extra"`   // 目录中代码未使用的额外人事动作
}

// CheckCatalog 核对 PLAT_SCOPE_CATALOG_FILE 中每份企业账套目录都登记了全部人事动作。
func CheckCatalog() (*CatalogCheckReport, error) {
	catalogs, err := scopecatalog.LoadAll()
	if err != nil {
		return nil, ErrInvalid
	}
	wanted := per.PersonnelActionNames()
	report := &CatalogCheckReport{OK: true, Actions: wanted, Missing: []CatalogMissing{}, Extra: []CatalogMissing{}}
	// 每份目录独立检查，缺项定位到实际企业账套。
	for _, catalog := range catalogs {
		report.checkCatalog(catalog, wanted)
	}
	return report, nil
}

// checkCatalog 逐项比较一份目录，额外动作只列出不判为缺项。
func (r *CatalogCheckReport) checkCatalog(catalog scopecatalog.Catalog, wanted []string) {
	have := personnelActionSet(catalog)
	r.addMissing(catalog, wanted, have)
	r.addExtra(catalog, wanted, have)
}

// personnelActionSet 只索引人事资源的动作，其他模块目录项不参与。
func personnelActionSet(catalog scopecatalog.Catalog) map[string]bool {
	have := map[string]bool{}
	for _, item := range catalog.Items {
		if item.Resource == "personnel" {
			have[item.Action] = true
		}
	}
	return have
}

// addMissing 列出代码已有但部署目录缺少的动作。
func (r *CatalogCheckReport) addMissing(catalog scopecatalog.Catalog, wanted []string, have map[string]bool) {
	for _, action := range wanted {
		if !have[action] {
			r.OK = false
			r.Missing = append(r.Missing, CatalogMissing{TenantID: catalog.TenantID, BookID: catalog.BookID, Action: action})
		}
	}
}

// addExtra 列出目录中代码未使用的额外动作，便于部署核对清理。
func (r *CatalogCheckReport) addExtra(catalog scopecatalog.Catalog, wanted []string, have map[string]bool) {
	var extra []string
	for action := range have {
		if !slices.Contains(wanted, action) {
			extra = append(extra, action)
		}
	}
	sort.Strings(extra)
	for _, action := range extra {
		r.Extra = append(r.Extra, CatalogMissing{TenantID: catalog.TenantID, BookID: catalog.BookID, Action: action})
	}
}
