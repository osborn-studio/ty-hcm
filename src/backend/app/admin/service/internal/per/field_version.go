// 当前资料权限按门店或公司一次定位。已有平台授予、原件用途、内容归属和拒绝策略仍然全部适用。
package per

import "go-wind-admin/app/admin/service/internal/policy"

// AllowsVersion 业务办理使用已核实的当前版本。拒绝缺版、必看依据失权和只看格写入。
func (a FieldAccess) AllowsVersion(q policy.Request, grants []policy.Grant, m FieldMatrix) bool {
	return m.Complete() && a.allows(q, grants, m)
}

// covers 所有资料、明细和步骤必看项使用同一版。缺少版本的旧判定只接受默认列。
func (s fieldStep) covers(m FieldMatrix, action string, reads, fields map[string]string) bool {
	for key := range reads {
		if m == nil {
			if fieldLimits[key].viewers&s.duty == 0 {
				return false
			}
			continue
		}
		// 店长另开的格必须恰为只读，错存的写格不能扩大授权。
		if s.duty == managing && optionalStoreView(key) && m["storeView"][key] != "read" {
			return false
		}
		if !m.Allows(action, key, s.edit && fields[key] == "write") {
			return false
		}
	}
	return len(reads) > 0
}
