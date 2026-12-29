// 在职名单逐行核实当前动作，原件解封前用受理时的门店编号整组过滤。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// openingStores 从本次统一核权结果取店，不以当前选店代表其他店。
func (r personnelRead) openingStores(action string) map[string]int64 {
	stores := map[string]int64{}
	for _, row := range r.proof.Rows {
		if row.Kind != "STORE" || stores[row.Key] != 0 || !r.matchStoreKey(row.Key, action) {
			continue
		}
		if id, err := per.RecordID(row.Key); err == nil {
			stores[row.Key] = id
		}
	}
	return stores
}

// checkStores 权限先于原号及人员检索，冻结原顺序以便按人裁剪。
func (x *openingSession) checkStores(rows []perfile.Row) error {
	action := "enroll_submit"
	// 同名补证复核原名单时没有新的启用请求，仍按经办人的提交范围检查。
	if x.in.GetDecision() != "" {
		action = "enroll_check"
	}
	allowed := x.access.openingStores(action)
	var stores []int64
	multi := false
	// 原行顺序决定后续公司与门店的对应关系。
	for _, r := range rows {
		key := r.Values["门店"]
		if allowed[key] == 0 {
			return roles.ErrForbidden
		}
		multi = multi || key != x.lookup.Store
		stores = append(stores, allowed[key])
	}
	// 旧版单店原件沿用主单组织，跨店仅保存授权定位。
	x.frozen.Stores, x.frozen.TemplateStore = nil, ""
	if multi {
		x.frozen.Stores, x.frozen.TemplateStore = stores, x.lookup.Store
	}
	return nil
}

// covered 核对和退回列表都先核全组范围，缺任一门店不返回人员。
func (f openingFrozen) covered(allowed map[string]int64, org int64) bool {
	if org <= 0 || allowed[fmt.Sprint(org)] == 0 {
		return false
	}
	if len(f.Stores) == 0 {
		return f.TemplateStore == ""
	}
	if f.Stores[0] != org || f.TemplateStore == "" {
		return false
	}
	// 第一行以外的每家门店也须具备当前动作。
	for _, id := range f.Stores {
		if allowed[fmt.Sprint(id)] == 0 {
			return false
		}
	}
	return true
}

// storeAt 历史单店没有额外门店数组。新单行数不符则不能采信。
func (v *openingItem) storeAt(i int) int64 {
	if len(v.f.Stores) == 0 {
		return v.doc.OrgID
	}
	if len(v.f.Stores) != len(v.lines) {
		return 0
	}
	return v.f.Stores[i]
}
