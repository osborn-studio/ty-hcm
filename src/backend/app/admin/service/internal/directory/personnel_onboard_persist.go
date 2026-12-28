// 生效行、占用、核准依据及业务变更统一依托执行回执的事务。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	id "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	term "go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/perstore"
	"time"
)

// persist 任一写入失败，原业务事务包括执行结果一起回滚。
func (x *localEntry) persist(cmd, event int64) error {
	person, err := x.persistEntry(cmd, event)
	if err != nil {
		return err
	}
	// 新人的工作和原单全部落定后再按最新全集重查其他在办同名组。
	return x.refreshOtherNames(person, cmd)
}

// persistEntry 依次建档、绑定、落生效行并完成依据登记。
func (x *localEntry) persistEntry(cmd, event int64) (*ent.HcmPerPerson, error) {
	person, err := x.registerPerson()
	if err != nil {
		return nil, err
	}
	// 绑定真实账号和门店范围后才能写生效行。
	if err = x.bindEntry(person); err != nil {
		return nil, err
	}
	x.rows.PersonID, x.rows.EventID = person.ID, event
	return x.insertEntry(cmd, person)
}

// bindEntry 绑定账号并登记门店范围。
func (x *localEntry) bindEntry(person *ent.HcmPerPerson) error {
	if err := x.bindEmployee(person); err != nil {
		return err
	}
	return x.coverage(person.PersonNo)
}

// insertEntry 免职级分配后写生效行并完成批准依据登记。
func (x *localEntry) insertEntry(cmd int64, person *ent.HcmPerPerson) (*ent.HcmPerPerson, error) {
	if err := x.exemptAssignment(); err != nil {
		return nil, err
	}
	// 插入工作、任职及首职段后再登记批准依据和审计。
	emp, segment, err := x.rows.Insert(x.ctx, x.Tx)
	if err != nil {
		return nil, err
	}
	if err = x.finalize(cmd, emp, segment); err != nil {
		return nil, err
	}
	return person, nil
}

// finalize 绑定到真实首职之后，再登记批准依据及业务审计。
func (x *localEntry) finalize(cmd, emp, segment int64) error {
	log := entryChanges{localEntry: x, changeBatch: x.changeLog(cmd, x.rows.EventID)}
	if err := log.occupy(segment); err != nil {
		return err
	}
	if err := log.writeBasis(segment); err != nil {
		return err
	}
	if x.issued != nil {
		if err := log.installIssued(emp); err != nil {
			return err
		}
	}
	return log.recordRows(emp, segment)
}

// registerPerson 只有新人新建档案，异雇主仅增加核准的公司域标识。
func (x *localEntry) registerPerson() (*ent.HcmPerPerson, error) {
	if x.issued != nil {
		if x.person != nil {
			return x.person, nil
		}
		return x.lookup.ConfirmIssued(x.ctx, x.Tx, x.issued.candidate(x.registered.Docket))
	}
	if x.person == nil {
		return x.lookup.ConfirmNew(x.ctx, x.Tx, x.row.ID)
	}
	return x.person, x.lookup.BindEmployer(x.ctx, x.Tx, x.row.ID, x.person.ID)
}

// entryChanges 批量写入同一次事件的变更。
type entryChanges struct {
	*localEntry
	*changeBatch // 与异动共用业务变更记录
}

// changeBatch 按原单修订把属性变化绑定到同一次事件。
type changeBatch struct {
	ticket  *approvalTicket           // 实际业务修订
	event   int64                     // 不可变事件
	cmd     int64                     // 业务受理
	changes []*ent.HcmPerChangeCreate // 当前申请全部事实的版本
}

// writeBasis 将实际采用的原批准版本随任职归档，原件的摘要与正文相符。
func (x *entryChanges) writeBasis(segment int64) error {
	r, p := x.rows, *x.policyRow
	// 正式异动的目标段已随原件冻结免占说明，只有入职须在此补入。
	if x.body.Term == nil {
		if err := r.ExemptBasis(&p); err != nil {
			return err
		}
	}
	return x.writeApprovalBasis(segment, &p)
}

// payrollOrigin 只给正式登记且已核准的来源写新版标识，旧原单保留原格式。
func (x *entryChanges) payrollOrigin(segment int64) perstore.PayrollOrigin {
	r, p := x.rows, x.policyRow
	o := perstore.PayrollOrigin{Version: 1, Tenant: r.Tenant, Job: r.EmploymentNo, Segment: segment, Prior: x.priorSegment,
		Revision: r.Revision, From: r.Day.Format(time.DateOnly), Evidence: r.Proof, Policy: p.ID, Key: p.PolicyKey, Edition: p.RevisionNo, Approval: p.ApprovalRef,
		System: x.body.SourceSystem, Claim: x.claimKey(), ClaimVersion: x.body.Version, ClaimDigest: x.claimDigest()}
	if r.Until != nil {
		o.Until = r.Until.Format(time.DateOnly)
	}
	if x.issued != nil {
		o.Schema = "DIRECT"
	} else if x.owners != nil && (x.body.Selection != nil || x.body.AssignmentDept != "") {
		o.Schema = "MOVE"
	}
	return o
}

// writeApprovalBasis 一次构造整段全部对象，编码失败时不保存任何依据。
func (x *entryChanges) writeApprovalBasis(segment int64, p *ent.HcmPerPolicy) error {
	r, o := x.rows, x.payrollOrigin(segment)
	keys := [][2]string{{"ORG", x.proofRow.Org}, {"POSITION", r.Position}, {"QUOTA", r.Quota}, {"PAY_GROUP", r.PayGroup}, {"COST", x.proofRow.Center}}
	for _, rule := range x.duties(x.assignment(x.body.Key)) {
		keys = append(keys, [2]string{"RESPONSIBILITY", rule.Duty})
	}
	rows := make([]*ent.HcmPerBasisCreate, 0, len(keys))
	// 核准行和实际对象逐行对应。
	for _, k := range keys {
		row := x.Tx.HcmPerBasis.Create().SetTenantID(r.Tenant).SetOriginBookID(r.Book).SetRevisionID(r.Revision).SetSegmentID(segment).
			SetValidFrom(r.Day).SetNillableValidUntil(r.Until).SetKind(k[0]).SetSourceKey(p.PolicyKey).SetObjectKey(k[1]).SetSourceVersion(p.RevisionNo).SetEvidence(r.Proof)
		if err := o.Stamp(row, p, k[0], k[1]); err != nil {
			return err
		}
		rows = append(rows, row)
	}
	return x.storeBasis(rows)
}

// storeBasis 由批量写入的实际主键形成受控后像。
func (x *entryChanges) storeBasis(rows []*ent.HcmPerBasisCreate) error {
	saved, err := x.Tx.HcmPerBasis.CreateBulk(rows...).Save(x.ctx)
	if err != nil {
		return err
	}
	for _, v := range saved {
		x.add("BASIS", v.ID, 1)
	}
	return nil
}

// changeLog 入职和异动的审计均指回真实受理号。
func (t *approvalTicket) changeLog(cmd, event int64) *changeBatch {
	return &changeBatch{ticket: t, cmd: cmd, event: event}
}

// add 创建审计引用，不复制业务原文和证件标识。
func (x *changeBatch) add(kind string, id, version int64) *ent.HcmPerChangeCreate {
	r := x.ticket.row
	row := x.ticket.Tx.HcmPerChange.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetRevisionID(r.ID).SetCommandID(x.cmd).SetEventID(x.event).
		SetObjectKind(kind).SetObjectID(id).SetObjectVersion(version).SetAfterRef(fmt.Sprintf("%s:%d:%d", kind, id, version))
	x.changes = append(x.changes, row)
	return row
}

// recordRows 原有人员未修改时不重复登记，预占转实还须留存原版本。
func (x *entryChanges) recordRows(emp, segment int64) error {
	if err := x.recordDetails(emp); err != nil {
		return err
	}
	if x.person == nil {
		x.add("PERSON", x.rows.PersonID, 1)
	}
	x.add("EMPLOYMENT", emp, 1)
	x.add("SEGMENT", segment, 1)
	return x.Tx.HcmPerChange.CreateBulk(x.changes...).Exec(x.ctx)
}

// recordDetails 逐项登记新工号和其他新标识，状态用真实属性行号。
func (x *entryChanges) recordDetails(emp int64) error {
	r := x.rows
	tid, err := x.Tx.HcmPerTerm.Query().Where(term.TenantID(r.Tenant), term.RevisionID(r.Revision), term.EmploymentID(emp), term.Axis("STATUS")).OnlyID(x.ctx)
	if err != nil {
		return err
	}
	x.add("STATUS", tid, 1)
	// 原人的旧标识未被修改，不重复登记。
	ids, err := x.Tx.HcmPerIdentifier.Query().Where(id.TenantID(r.Tenant), id.RevisionID(r.Revision), id.PersonID(r.PersonID)).All(x.ctx)
	if err != nil {
		return err
	}
	if err = x.recordUses(emp, ids); err != nil {
		return err
	}
	for _, v := range ids {
		x.add("IDENTIFIER", v.ID, v.Version)
	}
	return nil
}
