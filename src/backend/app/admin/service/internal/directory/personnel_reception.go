// 接收资格已由真实目标店核验。办理和回查按业务日提取人员工号，不向接收店返回原任职。
package directory

import (
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
)

// nodeReceipt 回查仍按原办理节点的授权用途提供资料。
func (t *approvalTicket) nodeReceipt(node string) (*api.PersonnelApprovalReceipt, error) {
	if err := t.readReception(node); err != nil {
		return nil, err
	}
	return t.receipt(), nil
}

// readReception 跨雇主接收使用批准的新工号，沿用雇佣时只读本雇主的有效工号。
func (t *approvalTicket) readReception(node string) error {
	if node != "receive" {
		return nil
	}
	d := t.body.Term.OtherSide()
	if d == nil || !t.crossStore() {
		return ErrConflict
	}
	no := d.StaffNo
	// 同一雇主不创建新工号，取该雇佣业务日的在用编号。
	if d.Company == t.body.Term.Company {
		var err error
		no, err = t.receptionStaff()
		if err != nil {
			return err
		}
	}
	// 现有草稿回执没有独立的姓名字段。
	t.receiving = &api.PersonnelDraftData{StaffNo: &no, ArrivalDate: t.body.Data.ArrivalDate, PositionKey: &d.Position}
	return nil
}

// receptionStaff 按原批准雇佣、公司和生效日唯一定位工号，缺失或重叠须先纠正来源。
func (t *approvalTicket) receptionStaff() (string, error) {
	p, tenant := t.body.Term, t.row.TenantID
	day, err := time.Parse(time.DateOnly, p.Day)
	if err != nil {
		return "", ErrConflict
	}
	job, err := t.Tx.HcmPerEmployment.Query().Where(e.TenantID(tenant), e.EmploymentNo(p.Job), e.EmployerKey(p.Company),
		e.ValidFromLTE(day), e.Or(e.ValidUntilIsNil(), e.ValidUntilGT(day))).Select(e.FieldPersonID).Only(t.ctx)
	if err != nil {
		return "", termLookupError(err)
	}
	// 不读身份证件或其他公司的工号。
	id, err := t.Tx.HcmPerIdentifier.Query().Where(i.TenantID(tenant), i.PersonID(job.PersonID), i.Kind("STAFF"), i.Namespace(p.Company),
		i.ReplacedByIsNil(), i.ValidFromLTE(day), i.Or(i.ValidUntilIsNil(), i.ValidUntilGT(day))).Select(i.FieldValueKey).Only(t.ctx)
	if err != nil {
		return "", termLookupError(err)
	}
	return id.ValueKey, nil
}
