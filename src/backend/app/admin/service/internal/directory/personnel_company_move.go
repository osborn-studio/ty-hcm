// 一个门店有两个雇主时，门店授权不能区分公司，须同时核对两份独立的公司权限。
package directory

import (
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// companyMovePermit 同店换公司在送审、审批、执行和处置时，均按本次动作另核两家公司的独立授权。
func (t *approvalTicket) companyMovePermit(m *scopeproof.Colleague, q policy.Request) bool {
	p := t.body.Term
	if p.Axis != "TRANSFER" || p.Target.Object != t.body.Object || p.Store != t.body.Store {
		return false
	}
	// 每个公司由一条真实授权覆盖整套字段和本次用途。
	if !t.companyAction(m, q, p.Company) || !t.companyAction(m, q, p.Target.Company) {
		return false
	}
	// 同单新金额须再核原、目标公司各自的工资用途。
	salary, required := t.transferSalaryRequest(q)
	return !required || t.companyAction(m, salary, p.Company) && t.companyAction(m, salary, p.Target.Company)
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
		if it.Action == q.Action && err == nil && p.Node == q.Node && companyGrantAllows(q, p, row) {
			return true
		}
	}
	return false
}

// companyGrantAllows 仅调薪写入要求同一份授权另具工资读权。
func companyGrantAllows(q policy.Request, p scopecatalog.Profile, row scopeproof.Row) bool {
	if q.Action == "pay_change" {
		return salaryWriter(q, []policy.Grant{approvalGrant(q, p, row)})
	}
	return approvalAllowed(q, p, row)
}
