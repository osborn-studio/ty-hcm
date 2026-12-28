// 调出与接收在同一企业锁下核准，不按账号所在店推断。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"time"
	// 复用任职期间及核算规则。
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// transferChange 在每次批准、执行事务内重建，不能由客户端拼装。
type transferChange struct {
	exit *transferExit // 跨雇主才结束旧关系
	*termChange
	exitProof []string           // 离职时复核的本人免占原因密文摘要
	original  []*ent.HcmPerSeat  // 原实占
	parts     []*transferPart    // 调出时一并结束的已核准兼岗
	basis     []*ent.HcmPerBasis // 原段职责任职依据
	next      *localEntry        // 接收段审批与实际登记行
}

// reviewTransfer 复核两侧身份、原始占用和接收方核准件。
func (v *termChange) reviewTransfer() error {
	x := &transferChange{termChange: v}
	v.transfer = x
	if err := x.sourceRows(); err != nil {
		return err
	}
	// 切段前核对关联事实和其他雇佣。
	if err := x.dependencies(); err != nil {
		return err
	}
	if err := x.exitFacts(); err != nil {
		return err
	}
	return x.reviewSeat()
}

// reviewSeat 冻结接收名额依据，实际接收时再检查岗位和占用。
func (x *transferChange) reviewSeat() error {
	v := x.termChange
	seat, err := x.receivingSeat()
	if err != nil {
		return err
	}
	// 送审时可预占，目标占用的实时状态不纳入初次受理摘要。
	v.seat = seat
	if err = x.checkExemptions(); err != nil {
		return err
	}
	v.digest = orgDigest(v.digest, x.originalEvidence(), x.basis, seat, x.exit)
	if v.row == nil {
		return nil
	}
	return x.receive()
}

// sourceRows 不能借转移冲掉并行雇佣或改写已锁定段。
func (x *transferChange) sourceRows() error {
	j, s, d := x.job, x.segment, x.proof.Target
	if d == nil || x.entryStore(d.Object) != d.Store || d.Segment == s.SegmentNo {
		return roles.ErrConflict
	}
	p := orgfacts.Period{From: s.ValidFrom.Format(time.DateOnly)}
	if _, _, err := per.SplitTransfer(p, x.proof.Day); err != nil {
		return roles.ErrConflict
	}
	rows, err := x.Tx.HcmPerEmployment.Query().Where(hcmperemployment.TenantID(j.TenantID), hcmperemployment.PersonID(j.PersonID)).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	// 只变店时原用工类型、状态和工号保留。
	if j.EmployerKey == d.Company && d.Relation != j.RelationKind {
		return roles.ErrConflict
	}
	q := perstore.TransferJobs{Tenant: j.TenantID, Person: j.PersonID, Job: j.ID, From: j.EmployerKey, To: d.Company, Day: x.proof.Day}
	return q.Check(rows)
}

// dependencies 未重新核准的后续预约及跨越变动日的支援不得直接切断。
func (x *transferChange) dependencies() error {
	q, s := x.q, x.segment
	rows, err := x.Tx.HcmPerSegment.Query().Where(hcmpersegment.TenantID(q.Tenant), hcmpersegment.EmploymentID(s.EmploymentID),
		hcmpersegment.IDNEQ(s.ID), hcmpersegment.ReplacedByIsNil(), hcmpersegment.Or(hcmpersegment.ValidUntilIsNil(), hcmpersegment.ValidUntilGT(q.Day))).
		Order(ent.Asc(hcmpersegment.FieldID)).ForUpdate().All(x.ctx)
	if err != nil {
		return err
	}
	if err = x.occupied(); err != nil || len(rows) == 0 {
		return err
	}
	// 只有跨公司调入才随关系一并结束兼岗。
	if x.proof.Target == nil {
		return roles.ErrConflict
	}
	if x.job.EmployerKey == x.proof.Target.Company {
		return x.keepParts(rows)
	}
	return x.readParts(rows)
}

// keepParts 同公司调店或调岗保留独立兼岗，已派出支援仍须先处理。
func (x *transferChange) keepParts(rows []*ent.HcmPerSegment) error {
	for _, r := range rows {
		if r.Kind != "PART_TIME" || r.ShareKey == x.segment.ShareKey {
			return roles.ErrConflict
		}
	}
	return nil
}

// occupied 查实原占用，防止预占或其他段替代。
func (x *transferChange) occupied() error {
	if x.proof.Axis == "EXIT" && x.body.IssuedExit != "" && x.segment.SeatExempt {
		return x.reviewExemptExit()
	}
	q, s := x.q, x.segment
	if err := x.readOriginalSeats(); err != nil {
		return err
	}
	// 免占原段不产生席位，按受控原因及核准依据核对；其余段逐片核占用键。
	if !x.originalStartAllowed(s, q.Day) {
		return roles.ErrConflict
	}
	var err error
	// 原段责任记录与对应占用一起复查。
	x.basis, err = x.Tx.HcmPerBasis.Query().Where(hcmperbasis.TenantID(q.Tenant), hcmperbasis.SegmentID(s.ID), hcmperbasis.ReplacedByIsNil()).
		Order(ent.Asc(hcmperbasis.FieldID)).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	if !x.validOccupation(&transferPart{Post: s, Basis: x.basis, Seats: x.original}) {
		return roles.ErrConflict
	}
	return x.basisReady()
}

// originalStartAllowed 旧离职要求最后实占在截止前已开始，正式离职与调动按实际切片处理。
func (x *transferChange) originalStartAllowed(s *ent.HcmPerSegment, day time.Time) bool {
	if s.SeatExempt || x.proof.Axis != "EXIT" || x.owners != nil || x.body.IssuedExit != "" {
		return true
	}
	return len(x.original) > 0 && x.original[len(x.original)-1].ValidFrom.Before(day)
}

// readOriginalSeats 恢复后同一主岗由历史已释放与恢复后的实占共同覆盖，只查未被取代的分片。
func (x *transferChange) readOriginalSeats() error {
	q, s := x.q, x.segment
	states := []string{"USED"}
	if x.proof.Axis == "EXIT" && x.body.ExitItemsFrom != 0 {
		states = append(states, "RELEASED")
	}
	var err error
	x.original, err = x.Tx.HcmPerSeat.Query().Where(hcmperseat.TenantID(q.Tenant), hcmperseat.SegmentID(s.ID), hcmperseat.StateIn(states...),
		hcmperseat.SupersededByIsNil()).Order(ent.Asc(hcmperseat.FieldValidFrom, hcmperseat.FieldID)).ForUpdate().All(x.ctx)
	if err != nil {
		return termLookupError(err)
	}
	return nil
}

// basisReady 拒绝已配置后段的职责，不隐式删除已排好的任职依据。
func (x *transferChange) basisReady() error {
	return x.requiredBasis(x.basis, nil)
}

// requiredBasis 原主职开放，有限兼岗须保留其原有的批准终点。
func (x *transferChange) requiredBasis(rows []*ent.HcmPerBasis, end *time.Time) error {
	kinds := map[string]bool{}
	for _, b := range rows {
		if !valueOf(b.ValidUntil).Equal(valueOf(end)) || !b.ValidFrom.Before(x.q.Day) {
			return roles.ErrConflict
		}
		kinds[b.Kind] = true
	}
	// 任一必要依据缺失都不能默认为已核准。
	for _, key := range []string{"ORG", "POSITION", "QUOTA", "PAY_GROUP", "COST", "RESPONSIBILITY"} {
		if !kinds[key] {
			return roles.ErrConflict
		}
	}
	return nil
}

// receive 岗位和唯一主核算在本事务复查，不能借原店的资格代替。
func (x *transferChange) receive() error {
	d, s := x.proof.Target, x.seat
	if x.job.EmployerKey == d.Company && (s.Share != x.segment.ShareKey || s.Amount != x.segment.Fte) {
		return roles.ErrConflict
	}
	n, err := x.prepareReceiving()
	if err != nil {
		return err
	}
	x.next = n
	// 接收方有独立的组织和核算校验，同岗也不能跳过。
	err = x.keepOriginalUnits()
	if err != nil || !n.activePosition() || n.coverage(fmt.Sprint(x.job.PersonID)) != nil {
		return roles.ErrConflict
	}
	// 首次送审在本事务末尾预留，实际派发前重核原预留。
	if x.row.FlowRuleID != nil || d.SeatExempt {
		if err = n.reserveUnit(); err != nil {
			return roles.ErrConflict
		}
	}
	return nil
}

// prepareReceiving 使用原雇佣或本修订的唯一新雇佣，保留同一自然人。
func (x *transferChange) prepareReceiving() (*localEntry, error) {
	d, p := x.proof.Target, x.proof
	id, err := per.PlatformID(d.Store)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	// 统一按账套日历解释调动首日。
	loc, err := time.LoadLocation(x.team.Book.TimeZone)
	if err != nil {
		return nil, err
	}
	e := &entryExecution{approvalTicket: x.approvalTicket}
	e.current.DueAt, err = time.ParseInLocation(time.DateOnly, p.Day, loc)
	if err != nil {
		return nil, err
	}
	// 复用接收方的组织、日历和支付责任检查。
	n := &localEntry{priorSegment: x.segment.ID, entryExecution: e, proofRow: d.EntryProof, policyRow: x.source, lookup: x.q}
	n.proofRow.Org, n.proofRow.Arrival = d.Store, p.Day
	n.rows = x.receivingRows(int64(id))
	return n, x.receivingDepartment(n)
}

// receivingDepartment 旧审批保持原有依据，登记调动按正式名册确定部门。
func (x *transferChange) receivingDepartment(n *localEntry) error {
	if x.body.AssignmentDept == "" && (!x.registeredTransfer() || x.owners.docket.Kind != "MOVE") {
		return nil
	}
	if x.post != nil {
		n.rows.DepartmentID = &x.post.DepartmentID
		return nil
	}
	post, err := x.q.TransferPost(x.ctx, x.Tx.Client(), x.proof.Target)
	if err != nil {
		return err
	}
	x.post, n.rows.DepartmentID = post, &post.DepartmentID
	return nil
}

// receivingRows 创建接收段需要的事实，不复制原用工关系。
func (x *transferChange) receivingRows(id int64) perstore.OnboardRows {
	d, s := x.proof.Target, x.seat
	return perstore.OnboardRows{Tenant: x.q.Tenant, Book: x.q.Book, Revision: x.row.ID, PersonID: x.job.PersonID, Day: x.q.Day, OrgID: id, Company: d.Company,
		Relation: d.Relation, Status: d.Status, StaffNo: d.StaffNo, EmploymentNo: x.receivingJob(), Segment: d.Segment, Worksite: d.Worksite, Zone: d.Zone,
		Position: d.Position, Share: s.Share, FTE: s.Amount, Quota: d.Quota, Occupancy: d.Occupancy, ExemptRef: d.ExemptRef, PayGroup: d.PayGroup, Payor: d.Payor, Currency: d.Currency, Proof: x.source.ApprovalRef}
}

// receivingJob 只在跨雇主时独立建立新关系。
func (t *approvalTicket) receivingJob() string {
	p := t.body.Term
	if p.Company == p.Target.Company {
		return p.Job
	}
	return fmt.Sprintf("E%d", t.row.ID)
}

// beforeTransfer 调出视图取实际原段，受理后与批准内容一同冻结。
func (v *termChange) beforeTransfer() *api.PersonnelAssignmentView {
	s := v.segment
	return &api.PersonnelAssignmentView{Company: v.job.EmployerKey, Store: v.proof.Store, Position: s.PositionKey, Worksite: s.WorksiteKey, Quota: s.QuotaKey,
		PayGroup: s.PayGroup, SegmentNo: s.SegmentNo, ShareKey: s.ShareKey, Payor: s.PayorKey, EffectiveOn: s.ValidFrom.Format(time.DateOnly)}
}
