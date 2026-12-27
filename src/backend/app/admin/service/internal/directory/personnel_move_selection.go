// 新办按生效日核对接收岗位、算薪责任和原工作，不调用旧整单与独立占用来源。
package directory

import (
	"errors"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// readSelection 复验时重建目标，不以重查结果覆盖原修订，后续仍比较冻结内容。
func (t *approvalTicket) readSelection(q perstore.Lookup) (*termChange, error) {
	p := *t.body.Term
	if p.Axis != "TRANSFER" || p.Service != "PER_TRANSFER" || p.Target == nil {
		return nil, roles.ErrConflict
	}
	d := *p.Target
	p.Target = &d
	v := &termChange{approvalTicket: t, q: q, proof: p}
	if err := v.reviewOriginal(); err != nil {
		return nil, err
	}
	// 不允许已经结束、已改版或不属当前账套的工作重新建单。
	if v.job.Version != q.Version || v.job.ExitRef != nil || v.job.OriginBookID != q.Book {
		return nil, roles.ErrConflict
	}
	if err := v.moveSubject(); err != nil {
		return nil, err
	}
	if err := v.resolveSelection(); err != nil {
		return nil, err
	}
	return v.reviewKind()
}

// resolveSelection 岗位、部门、工作地在同一账套下核实，缺责任时仅可留稿。
func (v *termChange) resolveSelection() error {
	d := v.proof.Target
	post, err := v.q.TransferPost(v.ctx, v.Tx.Client(), d)
	if err != nil {
		return err
	}
	if fmt.Sprint(post.DepartmentID) != v.body.Selection.Department {
		return roles.ErrConflict
	}
	v.post = post
	d.Quota, d.Worksite = post.QuotaKey, post.LocationKey
	v.digest = orgDigest(v.subject, v.job, v.segment, v.proof.Book, v.proof.Day, post)
	return v.resolveDuty()
}

// resolveDuty 接收公司和门店都由已验证的业务对象确定。
func (v *termChange) resolveDuty() error {
	d := v.proof.Target
	q := v.q
	q.Store = d.Store
	r := perstore.DutyRequest{Company: d.Company, Group: d.PayGroup, PayrollKey: v.body.Selection.PayrollKey}
	f, err := q.Duty(v.ctx, v.Tx.Client(), r)
	if err != nil {
		return v.missingDuty(err)
	}
	return v.applyDuty(f)
}

// missingDuty 只有第一次保存草稿能暂缺配置，原待遇和经办权限仍需核实。
func (v *termChange) missingDuty(err error) error {
	if !errors.Is(err, perstore.ErrDutyMissing) || v.row != nil {
		return err
	}
	v.body.Selection.Incomplete = true
	v.digest = v.initialChoice()
	return nil
}

// initialChoice 待补资料的原始选择在首次送审时仍需原样相符。
func (v *termChange) initialChoice() string {
	d := v.proof.Target
	return orgDigest(v.job.ID, v.q.Version, v.segment.ID, v.subject, v.proof.Day, d.Store, d.Object, d.Company, d.Relation, d.Position, d.PayGroup,
		d.SeatExempt, d.ExemptRef, d.Occupancy, d.Segment, v.body.Selection)
}

// applyDuty 新主职为长期段，不能使用有截止日的单份资料覆盖未核准的后续期间。
func (v *termChange) applyDuty(f *perstore.DutyFacts) error {
	d := v.proof.Target
	if f.Duty.ValidUntil != nil || f.Payroll.ValidUntil != nil || f.Worksite != d.Worksite {
		return v.missingDuty(errors.Join(roles.ErrConflict, perstore.ErrDutyMissing))
	}
	p := f.EntryProof
	p.Segment, p.Position, p.Quota, p.Relation = d.Segment, d.Position, d.Quota, d.Relation
	if p.Company == v.proof.Company {
		p.Status = ""
	}
	d.EntryProof = p
	// 换组或换雇主由组合核定，不能让经办人省略政策键来绕开待遇接续。
	v.selectPayroll(f)
	v.digest = orgDigest(v.digest, v.proof, f.Duty.ID, f.Duty.Digest, f.Payroll.ID, f.Payroll.Digest)
	var err error
	v.source, err = f.TransferBasis(v.proof)
	return err
}

// matchesMoveBasis 只有首稿缺配置时分两次冻结，首稿选择不可改，送审后还必须全量复核。
func (v *termChange) matchesMoveBasis(d *ent.HcmPerDocket) bool {
	if s := v.body.Selection; s == nil || !s.Incomplete {
		return d.BasisDigest == v.digest
	}
	if d.BasisDigest != v.initialChoice() {
		return false
	}
	if v.row.ApprovalState != "DRAFT" || v.row.FlowRuleID != nil {
		return v.body.Digest == v.digest
	}
	// 仅补齐原始选择能唯一确定的资料，写入与送审在同一个事务。
	v.bindChange(v)
	return !v.body.Handover && v.prepareDocketVersions(d) == nil
}

// initialDigest 资料未齐时只登记已核过的经办选择，提交后以冻结摘要为准。
func (v *termChange) initialDigest() string {
	if v.body.Selection != nil && v.body.Selection.Incomplete {
		return v.initialChoice()
	}
	return v.digest
}

// selectPayroll 未指定组合时锁定唯一命中的组合，金额引用仍属于原申请。
func (v *termChange) selectPayroll(f *perstore.DutyFacts) {
	if v.body.Payroll == nil && (f.Company != v.proof.Company || f.PayGroup != v.segment.PayGroup) {
		v.body.Payroll = &movePayroll{}
	}
	if r := v.body.Payroll; r != nil && r.Key == "" {
		r.Key = f.Payroll.PolicyKey
	}
}
