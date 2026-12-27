// 只定位有本次范围依据的问题列，不把门店或工资组授权误报成登记号错误。
package directory

import (
	"go-wind-admin/app/admin/service/internal/perfile"
	"slices"
)

// scopeColumn 两个签认模板列序不同。核权失败后只用已有证据，不回显授权内容。
func (p ImportPermit) scopeColumn(layout perfile.ImportLayout, f perfile.ImportIdentity) int {
	fields := importColumns(layout)
	company, store, group := slices.Index(fields, "company")+1, slices.Index(fields, "store")+1, slices.Index(fields, "payGroup")+1
	if f.Company == "" || p.Request.Book != f.Book {
		return company
	}
	if p.Org < 1 || len(p.Request.Objects) == 0 {
		return store
	}
	// 门店范围未覆盖的行，不再猜测工资组或资料权。
	missing := store
	for _, grant := range p.Grants {
		if !slices.Contains(grant.Objects, p.Request.Objects[0]) {
			continue
		}
		missing = group
		if p.Request.Group != "" && slices.Contains(grant.Groups, p.Request.Group) {
			return p.deniedField(layout)
		}
	}
	return missing
}

// deniedField 只解释整行已拒绝的原因。不能用逐项通过代替同一份授权覆盖整行。
func (p ImportPermit) deniedField(l perfile.ImportLayout) int {
	q := p.Request
	q.Action, q.Menu, q.State, q.Flow, q.Node = "import", "personnel", "STATELESS", "", ""
	fields := importLeaves(l)
	for i, k := range importColumns(l) {
		if k == "" {
			continue
		}
		q.Fields = map[string]string{"file": "write", k: fields[k]}
		if !p.readWrite(q) {
			return i + 1
		}
	}
	return 1
}

// importColumns 两种核准模板按实际物理列对齐资料项，登记、账号和离散选项不借用资料列权。
func importColumns(l perfile.ImportLayout) []string {
	if l == perfile.OpeningLayout {
		return []string{"name", "phone", "identity.kind", "identity.number", "staffNo", "company", "department", "store", "position", "relation", "payGroup", "salary", "bank.name", "bank.number", "date", "status", "", "", "", "exemptReason"}
	}
	return []string{"", "name", "", "company", "store", "position", "relation", "payGroup", "salary", "date", "", "", "", "exemptReason"}
}
