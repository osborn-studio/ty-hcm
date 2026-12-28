// 同日调薪和不改变工资组合的调店可以分别生效，两张原单仍各自验权。
package directory

import (
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// keepsPayBasis 调店只在实际公司、发薪方、工资组及币种不变时保留原待遇。
func (v *termChange) keepsPayBasis() bool {
	a, b := v.segment, v.proof.Target
	return b != nil && v.proof.Axis == "TRANSFER" && v.body.Payroll == nil && v.job.EmployerKey == b.Company &&
		a.PayGroup == b.PayGroup && a.PayorKey == b.Payor && a.Currency == b.Currency
}

// salaryOrigin 批准依据保留原岗和原版本，只有已核实的同日调店允许还原截止前状态。
func (v *termChange) salaryOrigin() *ent.HcmPerSegment {
	if !v.salaryMove() {
		return v.segment
	}
	old := *v.segment
	old.UpdatedAt = time.Time{}
	if v.relocated != nil {
		old.ValidUntil = nil
		old.Version--
	}
	return &old
}

// sameDayTransfer 只有本工作当日已生效的调店可以解释主职段号变化。
func (v *termChange) sameDayTransfer() error {
	q, n := v.q, v.segment
	if !n.ValidFrom.Equal(q.Day) || n.OriginBookID != q.Book || v.row.ApprovalState != "APPROVED" {
		return roles.ErrConflict
	}
	p, err := v.appliedTransfer(n.RevisionID)
	if err != nil {
		return err
	}
	if !v.sameGroupTransfer(p) {
		return roles.ErrConflict
	}
	// 新岗及原岗各自核对主账和部门授权，旧店不能替新店签字。
	if err = v.authority(); err != nil {
		return err
	}
	if err = v.destinationSalary(p.Term.Target); err != nil {
		return err
	}
	return v.salaryBeforeTransfer()
}

// appliedTransfer 以新主岗的生效修订反查已办调动，段号相同不能代替原单。
func (v *termChange) appliedTransfer(revision int64) (*approvalPayload, error) {
	q, j := v.q, v.job
	doc, err := v.Tx.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.Kind("MOVE"), d.Stage("APPLIED"),
		d.PersonID(j.PersonID), d.EmploymentID(j.ID), d.CompanyKey(j.EmployerKey), d.RevisionID(revision)).ForShare().Only(v.ctx)
	if err != nil {
		return nil, termLookupError(err)
	}
	row, err := v.Tx.HcmRevision.Query().Where(r.TenantID(q.Tenant), r.BookID(q.Book), r.CaseID(doc.CaseID), r.ID(revision), r.ApprovalState("APPROVED")).ForShare().Only(v.ctx)
	if err != nil {
		return nil, termLookupError(err)
	}
	// 只能使用原审批载荷，转出段、接收段和生效日逐一对照。
	var p approvalPayload
	if json.Unmarshal(row.Payload, &p) != nil || p.Term == nil || p.Term.Target == nil || p.TransferFrom == nil || p.Payroll != nil {
		return nil, roles.ErrConflict
	}
	return &p, nil
}

// sameGroupTransfer 不允许调入、换组或借另一份任职解释本单的变化。
func (v *termChange) sameGroupTransfer(p *approvalPayload) bool {
	a, n := p.Term, v.segment
	if a.Axis != "TRANSFER" || a.Day != v.proof.Day || a.Company != v.job.EmployerKey || a.Job != v.proof.Job || a.Store != v.proof.Store || p.TransferFrom.SegmentNo != v.body.Segment {
		return false
	}
	t := a.Target
	return t.Company == a.Company && t.Segment == n.SegmentNo && t.Store == fmt.Sprint(n.OrgID) && t.PayGroup == n.PayGroup &&
		t.Currency == n.Currency && t.Payor == n.PayorKey && t.Position == n.PositionKey
}

// salaryBeforeTransfer 任职前段须恰好在同日截止，待遇仍由同一雇佣及两店共用政策承接。
func (v *termChange) salaryBeforeTransfer() error {
	n, q := v.segment, v.q
	old, err := v.Tx.HcmPerSegment.Query().Where(s.TenantID(q.Tenant), s.OriginBookID(q.Book), s.EmploymentID(v.job.ID),
		s.Kind("PRIMARY"), s.ReplacedByIsNil(), s.SegmentNo(v.body.Segment), s.ValidUntil(q.Day), s.ValidFromLT(q.Day)).ForShare().Only(v.ctx)
	if err != nil {
		return termLookupError(err)
	}
	if fmt.Sprint(old.OrgID) != v.proof.Store || old.PayGroup != n.PayGroup || old.Currency != n.Currency || old.PayorKey != n.PayorKey || old.Version <= 1 {
		return roles.ErrConflict
	}
	v.segment, v.relocated = old, n
	return nil
}

// destinationSalary 新店按现时字段政策和实际经办、终审、委托、执行人分别验证。
func (v *termChange) destinationSalary(target *perstore.TransferTarget) error {
	if len(v.tasks) == 0 || v.entryStore(target.Object) != target.Store {
		return roles.ErrConflict
	}
	fields, err := perstore.LoadFieldVersions(v.ctx, v.Tx.Client(), v.q.Tenant, []string{target.Company})
	if err != nil {
		return err
	}
	f, ok := fields.Resolve(target.Company, v.segment.OrgID)
	if !ok || salaryMatrix(f) != nil {
		return roles.ErrForbidden
	}
	// 复用调薪动作的同一份授权规则，仅切换当前核验的门店和目录对象。
	view := *v.approvalTicket
	view.body.Object, view.body.Store = target.Object, target.Store
	if !view.permit(v.team.Members[v.Value.Owner.MemberID], "entry", "submit", "DRAFT") || !view.permit(v.me, "execute", "execute", "READY") {
		return roles.ErrForbidden
	}
	return view.destinationApprovers(v.tasks[len(v.tasks)-1])
}

// destinationApprovers 原批准人及其委托人都必须在接收店保有工资批准和阅读权。
func (t *approvalTicket) destinationApprovers(task *ent.HcmTask) error {
	if task.State != "APPROVED" || task.RevisionID != t.row.ID || task.NodeCode != "approve" {
		return roles.ErrConflict
	}
	for _, id := range []*int64{task.AssigneeMemberID, task.PrincipalMemberID} {
		if id != nil && !t.permit(t.team.Members[uint32(*id)], "approve", "approve", "PENDING") {
			return roles.ErrForbidden
		}
	}
	return nil
}
