// 一个门店有两个雇主时，门店授权不能区分公司，须同时核对两份独立的公司权限。
package directory

import (
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// companyMovePermit 只有同店换公司走此分支。执行处置仍用独立动作核对原门店和两侧期间。
func (t *approvalTicket) companyMovePermit(m *scopeproof.Colleague, q policy.Request) bool {
	p := t.body.Term
	if p.Axis != "TRANSFER" || p.Target.Object != t.body.Object || p.Store != t.body.Store {
		return false
	}
	if q.Node == "execute" {
		return true
	}
	// 每个公司由一条真实授权覆盖整套字段和本次用途。
	return t.companyAction(m, q, p.Company) && t.companyAction(m, q, p.Target.Company)
}

// companyAction 公司号只用授权目录与当期组织树的交集，不能把名称、工资组或门店号当作公司号。
func (t *approvalTicket) companyAction(m *scopeproof.Colleague, q policy.Request, code string) bool {
	key := t.team.CompanyKeys[code]
	if key == "" {
		return false
	}
	items := personnelItems(t.team.Catalog)
	for _, row := range m.Rows {
		if row.Kind != "COMPANY" || row.Key != key || row.Group != "" {
			continue
		}
		// TeamAt 已核实该叶子的真实对象和账号绑定，再检查原件中的授权用途。
		it := items[row.ItemID]
		p, err := scopecatalog.NormalizeProfile(it.Profile)
		q.Objects = []string{row.ObjectID}
		if it.Action == q.Action && err == nil && p.Node == q.Node && approvalAllowed(q, p, row) {
			return true
		}
	}
	return false
}
