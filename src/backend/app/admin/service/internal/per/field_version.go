// 当前资料权限按门店或公司一次定位。已有平台授予、原件用途、内容归属和拒绝策略仍然全部适用。
package per

import "go-wind-admin/app/admin/service/internal/policy"

// AllowsVersion 业务办理使用已核实的当前版本。拒绝缺版、必看依据失权和只看格写入。
func (a FieldAccess) AllowsVersion(q policy.Request, grants []policy.Grant, m FieldMatrix) bool {
	if !m.Complete() || !a.Allows(q, grants) {
		return false
	}
	step := fieldSteps[q.Action]
	fields := q.Fields
	if step.edit {
		fields = a.changes()
	}
	// 所有资料、明细和步骤必看项使用同一版，禁止把可看的内容拼到另一职责的写授权。
	reads := a.reads(q, step, fields)
	for key := range reads {
		if !m.Allows(q.Action, key, step.edit && fields[key] == "write") {
			return false
		}
	}
	return len(reads) > 0
}
