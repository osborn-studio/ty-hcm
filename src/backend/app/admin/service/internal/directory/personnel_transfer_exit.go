// 跨雇主转移保留永久号，原雇佣、状态和工号与新雇佣一并交割。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// transferExit 针对同一雇佣核对开放属性，其他用工关系原样保留。
type transferExit struct {
	Staff *ent.HcmPerIdentifier // 原公司工号
	Terms []*ent.HcmPerTerm     // 本关系开放属性
}

// exitFacts 已预约变更不可因跨雇主接收而隐式取消。
func (x *transferChange) exitFacts() error {
	j, q := x.job, x.q
	query := x.Tx.HcmPerTerm.Query().Where(hcmperterm.TenantID(q.Tenant), hcmperterm.EmploymentID(j.ID), hcmperterm.ReplacedByIsNil(),
		hcmperterm.Or(hcmperterm.ValidUntilIsNil(), hcmperterm.ValidUntilGT(q.Day)))
	// 同组调店不截止待遇，待遇链及两店覆盖由 groupOrigin 独立核准。
	if x.keepsPayBasis() {
		query.Where(hcmperterm.AxisNEQ("PAY_BASIS"))
	}
	terms, err := query.Order(ent.Asc(hcmperterm.FieldID)).ForShare().All(x.ctx)
	if err != nil {
		return err
	}
	// 先检查状态和待遇能否截止。
	if !canEndTerms(terms, q) {
		return roles.ErrConflict
	}
	if x.proof.Target != nil && x.job.EmployerKey == x.proof.Target.Company {
		return nil
	}
	return x.exitStaff(terms)
}

// exitStaff 接收时不能借用别人的工号或原公司的账号资料。
func (x *transferChange) exitStaff(terms []*ent.HcmPerTerm) error {
	j, q := x.job, x.q
	staff, err := x.Tx.HcmPerIdentifier.Query().Where(hcmperidentifier.TenantID(q.Tenant), hcmperidentifier.PersonID(j.PersonID),
		hcmperidentifier.Namespace(j.EmployerKey), hcmperidentifier.Kind("STAFF"), hcmperidentifier.ReplacedByIsNil(),
		hcmperidentifier.ValidUntilIsNil(), hcmperidentifier.ValidFromLT(q.Day)).ForShare().Only(x.ctx)
	if err != nil {
		return termLookupError(err)
	}
	// 离职不建立新的接收公司工号。
	x.exit = &transferExit{Staff: staff, Terms: terms}
	if x.proof.Axis == "EXIT" {
		return nil
	}
	// 原单送审核对接收公司实际号主，草稿和系统发号单不使用旧来源的占位号。
	if x.owners != nil || x.row == nil || x.row.FlowRuleID == nil {
		return nil
	}
	return x.checkStaff()
}

// canEndTerms 依赖区间须连续，不能产生空的旧状态段。
func canEndTerms(rows []*ent.HcmPerTerm, q perstore.Lookup) bool {
	status := false
	for _, r := range rows {
		if r.ValidUntil != nil || !r.ValidFrom.Before(q.Day) {
			return false
		}
		if r.Axis == "STATUS" {
			status = true
		}
	}
	return status
}

// checkStaff 同一接收公司同一工号在新有效期内不得重叠。
func (x *transferChange) checkStaff() error {
	// 新办由号段服务按实际本人历史核实沿用或新发，没有预填工号。
	if x.body.Selection != nil {
		return nil
	}
	d, q := x.proof.Target, x.q
	if d.StaffNo == "" {
		return roles.ErrConflict
	}
	busy, err := x.Tx.HcmPerIdentifier.Query().Where(hcmperidentifier.TenantID(q.Tenant), hcmperidentifier.Namespace(d.Company),
		hcmperidentifier.Kind("STAFF"), hcmperidentifier.ValueKey(d.StaffNo), hcmperidentifier.ReplacedByIsNil(),
		hcmperidentifier.Or(hcmperidentifier.ValidUntilIsNil(), hcmperidentifier.ValidUntilGT(q.Day))).Exist(x.ctx)
	if err == nil && busy {
		return roles.ErrConflict
	}
	return err
}

// receiveSegment 同雇主仅追加主职，跨雇主先按原单结束旧关系。
func (x *transferChange) receiveSegment(log *entryChanges) (int64, error) {
	r := x.next.rows
	if x.exit == nil {
		return r.InsertPrimary(x.ctx, x.Tx, x.job.ID)
	}
	if err := x.endJob(log.changeBatch); err != nil {
		return 0, err
	}
	// 旧雇佣关闭成功后才创建接收关系。
	emp, segment, err := r.Insert(x.ctx, x.Tx)
	if err != nil {
		return 0, err
	}
	// 同一修订只新建一份接收工作，不能沿用调出公司的资料用途。
	q := data.ProfileWorkQuery{Tenant: r.Tenant, Person: r.PersonID, At: x.Now}
	if err := q.ShareOpening(x.ctx, x.Tx, r.Revision, 1); err != nil {
		return 0, err
	}
	log.add("EMPLOYMENT", emp, 1)
	return segment, log.recordDetails(emp)
}

// endJob 结束一份明确的原关系及其唯一工号。
func (x *transferChange) endJob(log *changeBatch) error {
	j, s := x.job, x.exit.Staff
	end := originalEnd(j.ValidUntil, hcmperemployment.ValidUntilIsNil, hcmperemployment.ValidUntil)
	err := x.Tx.HcmPerEmployment.UpdateOne(j).Where(end, hcmperemployment.Version(j.Version)).
		SetValidUntil(x.q.Day).SetExitRef(x.revisionRef()).SetLastEventID(log.event).SetUpdatedAt(x.Now).AddVersion(1).Exec(x.ctx)
	if err != nil {
		return err
	}
	log.closeRow("EMPLOYMENT", j.ID, j.Version)
	// 原工号不转到新公司，也不复用原雇佣号。
	err = x.Tx.HcmPerIdentifier.UpdateOne(s).Where(hcmperidentifier.ValidUntilIsNil(), hcmperidentifier.Version(s.Version)).
		SetValidUntil(x.q.Day).AddVersion(1).SetUpdatedAt(x.Now).Exec(x.ctx)
	if err != nil {
		return err
	}
	log.closeRow("IDENTIFIER", s.ID, s.Version)
	if err = x.closeStaffUse(log); err != nil {
		return err
	}
	return x.endTerms(log)
}

// endTerms 批量结束旧状态、职级和待遇，禁止推断接收方待遇。
func (x *transferChange) endTerms(log *changeBatch) error {
	var ids []int64
	for _, r := range x.exit.Terms {
		ids = append(ids, r.ID)
		log.closeRow(r.Axis, r.ID, 1)
	}
	n, err := x.Tx.HcmPerTerm.Update().Where(hcmperterm.TenantID(x.q.Tenant), hcmperterm.IDIn(ids...), hcmperterm.ValidUntilIsNil()).
		SetValidUntil(x.q.Day).Save(x.ctx)
	if err == nil && n != len(ids) {
		return ErrConflict
	}
	return err
}
