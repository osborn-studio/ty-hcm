// 正式发单在原单、签署事实和已批资料间逐一核实，不通过旧名单申请本地处理。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"
)

// issuedWork 只在执行事务内持有核准的原值，不进入回执或审计。
type issuedWork struct {
	terms   per.IssueTerms      // 当前有效的密封安排
	profile *data.IssuedProfile // 查重和建档使用相同密文
}

// inspectIssued 只有当前指令、原单与工资组合均匹配才装配本地办理。
func (t *entryExecution) inspectIssued(q perstore.Lookup) error {
	if t.registered == nil || t.registered.Docket.Kind != "ENTRY" {
		return ErrConflict
	}
	d, b := t.registered.Docket, t.body.Issued
	f, err := q.Duty(t.ctx, t.Tx.Client(), perstore.DutyRequest{Company: d.CompanyKey, Group: t.body.Data.GetPayGroup()})
	if err != nil {
		return err
	}
	if b.Duty != f.Duty.ID || b.Payroll != f.Payroll.ID || f.Duty.ValidUntil != nil || f.Payroll.ValidUntil != nil {
		return ErrConflict
	}
	// 到岗证明来自本代签署，责任资料仅提供已经双人核准的核算字段。
	return t.issuedLocal(q, f)
}

// issuedLocal 正式责任资料原件不改写，本次办理事实单独留在生效依据。
func (t *entryExecution) issuedLocal(q perstore.Lookup, f *perstore.DutyFacts) error {
	proof := t.issuedProof(f.EntryProof)
	x := &localEntry{entryExecution: t, lookup: q, proofRow: proof, issued: &issuedWork{}}
	if err := x.readIssued(f.Unit); err != nil {
		return err
	}
	row, err := x.proofRow.ArrivalBasis(f.Duty)
	if err != nil {
		return err
	}
	x.policyRow = row
	if err = t.bindLocal(x); err != nil || !t.facts.Arrived {
		return err
	}
	return x.placement()
}

// issuedProof 亲验已由原报到与当次指令交叉核对，尚未具备证据的原单不得标为已到。
func (t *entryExecution) issuedProof(v perstore.EntryProof) perstore.EntryProof {
	b, a := t.body, t.body.Data
	v.Book, v.Source, v.Version, v.Segment = fmt.Sprint(t.row.BookID), b.Key, b.Version, b.Segment
	v.Revision, v.Arrival, v.Service, v.Authority = fmt.Sprint(t.row.ID), a.GetArrivalDate(), "PER_ENTRY", "LOCAL"
	if !t.amendedDue.IsZero() {
		v.Arrival = t.registered.Instruction.EffectiveDay.Format(time.DateOnly)
	}
	v.Org, v.Position, v.Quota, v.Relation = v.Store, a.GetPositionKey(), a.GetQuotaKey(), a.GetRelation()
	if check := t.registered.Inspection; check != nil {
		v.Attendance, v.State = fmt.Sprint(check.ID), "ARRIVED"
	}
	return v
}

// readIssued 仅实到建档读取本人证件，其他处置不解封工资和卡片。
func (x *localEntry) readIssued(unit string) error {
	if !x.corresponds() {
		return ErrConflict
	}
	if x.registered.Inspection == nil {
		return nil
	}
	q := x.seatTerms(x.body.Issued.Offer)
	a, err := q.Approved(x.ctx, x.Tx, x.capacityStore())
	if err != nil {
		return err
	}
	if a.Currency != x.proofRow.Currency || a.Unit != unit || a.PayGroup != x.proofRow.PayGroup {
		return ErrConflict
	}
	// 姓名与证件必须仍指向已核准的密封版本。
	return x.acceptIssued(q, a)
}

// acceptIssued 调整过的试用末日只来自已核生效的子单。
func (x *localEntry) acceptIssued(q data.EntryCapacity, a per.IssueTerms) error {
	if x.body.DateTrial != "" {
		a.Arrangement.TrialUntil = x.body.DateTrial
	}
	x.issued.terms = a
	x.proofRow.Status = "REGULAR"
	if a.Arrangement.TrialUntil != "" {
		x.proofRow.Status = "PROBATION"
	}
	return x.readApplicant(q)
}

// readApplicant 仅访问本次已签声明及查重所需的本人资料。
func (x *localEntry) readApplicant(q data.EntryCapacity) error {
	var err error
	x.issued.profile, err = q.Applicant(x.ctx, x.Tx, x.capacityStore())
	if err != nil {
		return err
	}
	return x.issuedPerson()
}

// placement 送审依据复核过岗位及上级当日任职，此处用已核准的自然人键定位同一档案。
func (x *localEntry) placement() error {
	a := x.issued.terms.Arrangement
	dept, err := per.RecordID(a.Department)
	if err != nil {
		return ErrConflict
	}
	id, err := x.Tx.HcmPerPerson.Query().Where(p.TenantID(x.rows.Tenant), p.PersonKey(a.Supervisor), p.State("ACTIVE"), p.CanonicalIDIsNil()).ForShare().OnlyID(x.ctx)
	if err != nil {
		return err
	}
	x.rows.DepartmentID, x.rows.SupervisorID = &dept, &id
	// 试用只登记计划提醒，不裁短状态生效期间。
	if a.TrialUntil != "" {
		last, err := time.Parse(time.DateOnly, a.TrialUntil)
		if err != nil || last.Before(x.rows.Day) {
			return ErrConflict
		}
		next := last.AddDate(0, 0, 1)
		x.rows.PlannedUntil = &next
	}
	return nil
}

// issuedPerson 强命中不得新建第二人，已登记的原人须与当前证件归属相符。
func (x *localEntry) issuedPerson() error {
	d := x.registered.Docket
	rows, err := data.LockCandidates(x.ctx, x.Tx, x.issued.profile.Identity)
	if err != nil {
		return err
	}
	// 多个历史候选必须指向同一人。
	var owner int64
	for _, r := range rows {
		if r.Strong {
			if d.PersonID == nil || *d.PersonID != r.Root || d.SubjectKey != r.Owner {
				return ErrConflict
			}
			owner = r.Root
		}
	}
	if d.PersonID == nil {
		return x.issuedNames(rows)
	}
	// 人员主键均为正数，无强命中时不会读到原人。
	x.person, err = x.Tx.HcmPerPerson.Query().Where(p.TenantID(d.TenantID), p.ID(owner), p.PersonKey(d.SubjectKey), p.State("ACTIVE")).ForUpdate().Only(x.ctx)
	return err
}

// issuedNames 有新同名人员或旧候选失效时，必须回到本代复核，不能沿用原结论。
func (x *localEntry) issuedNames(rows []perstore.Candidate) error {
	op := &perstore.Takeover{Docket: x.registered.Docket}
	if err := op.ReadNames(x.ctx, x.Tx); err != nil {
		return err
	}
	if len(rows) != len(op.Names) {
		return ErrConflict
	}
	// 核对集合成员，不能只比较人数。
	checked := map[int64]bool{}
	for _, v := range op.Names {
		checked[*v.CandidateID] = true
	}
	for _, r := range rows {
		if !checked[r.ID] {
			return ErrConflict
		}
	}
	return nil
}

// candidate 建档仍需在发号后核实号主，不接受客户提交的身份或名单来源。
func (w *issuedWork) candidate(d *ent.HcmPerDocket) perstore.IssuedPerson {
	v := w.profile.Identity
	return perstore.IssuedPerson{Doc: d, Name: v.Name, Document: v.Document, Marker: v.Marker}
}

// installIssued 在真实雇佣和主职建成后建立期限轴及个人用途。
func (x *entryChanges) installIssued(emp int64) error {
	r, a := x.rows, x.issued.terms
	use := data.SecretUse{Tenant: r.Tenant, Book: r.Book, Person: r.PersonID, Company: r.Company, Case: x.row.CaseID, Command: x.cmd,
		Subject: x.registered.Docket.SubjectKey, Scope: fmt.Sprintf("entry/%d/SALARY", r.Revision)}
	pay := data.FirstPay{Use: use, Employment: emp, Policy: x.body.Issued.Payroll, Group: r.PayGroup, Currency: r.Currency, Unit: a.Unit, Amount: a.Arrangement.PayAmount, Proof: r.Proof}
	out, err := pay.Install(x.ctx, x.Tx, x.capacityStore())
	if err != nil {
		return err
	}
	x.add("PAY", out.Pay.ID, 1)
	x.add("PAY_BASIS", out.Basis.ID, 1)
	x.add("RELATION", out.Relation.ID, 1)
	// 原人加工作只增加合法用途，不改写共用现值。
	if x.person != nil {
		w := data.FirstWork{Person: r.PersonID, Employment: emp, Command: x.cmd, At: x.Now}
		return x.issued.profile.ShareWork(x.ctx, x.Tx, w)
	}
	return x.installProfile(emp)
}

// installProfile 审计只登记本次采用的资料版次。
func (x *entryChanges) installProfile(emp int64) error {
	w := data.FirstWork{Person: x.rows.PersonID, Employment: emp, Command: x.cmd, At: x.Now}
	rows, err := x.issued.profile.Install(x.ctx, x.Tx, w)
	if err != nil {
		return err
	}
	for _, row := range rows {
		x.add("PROFILE", row.ID, row.Version)
	}
	return nil
}
