// 本地服务只在原命令的事务中核准和写入，不通过客户端注册处理方。
package directory

import (
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// localEntry 仅在持有当前企业锁的业务事务中有效。
type localEntry struct {
	priorSegment int64 // 调动或兼岗办理时已核准的原段
	*entryExecution
	lookup        perstore.Lookup             // 原始来源
	proofRow      perstore.EntryProof         // 实际到岗
	policyRow     *ent.HcmPerPolicy           // 核准依据
	rows          perstore.OnboardRows        // 正式行
	bookZone      string                      // 实际接收主账的时区，不能使用工作地点的时区。
	staffOwner    int64                       // 本次实际使用的永久号主
	person        *ent.HcmPerPerson           // 同范围独立雇主已核准的原人
	bindExemption func(int64) (*int64, error) // 本事务核准的免占原因写入器
	issued        *issuedWork                 // 正式登记仅按当前批准及实际亲验建立工作
}

// inspectLocal 只有核准服务绑定当前受理版本时才进入本地流程。
func (t *entryExecution) inspectLocal() error {
	day, err := time.Parse(time.DateOnly, t.body.Data.GetArrivalDate())
	version, verr := per.RecordID(t.body.Version)
	if err != nil || verr != nil {
		return ErrConflict
	}
	q := perstore.Lookup{Tenant: t.row.TenantID, Book: t.row.BookID, Store: t.body.Store, Key: t.body.Key, Version: version, Day: day}
	if t.body.Issued != nil {
		return t.inspectIssuedDate(q)
	}
	// 旧批准件只对切换前的原单适用。
	p, row, err := q.EntryApproval(t.ctx, t.Tx.Client(), t.body.Segment)
	if errors.Is(err, roles.ErrNotFound) || errors.Is(err, roles.ErrConflict) {
		return nil
	}
	if err != nil {
		return err
	}
	// 服务批准与原单业务字段逐项匹配，外部执行不会进入本地生效。
	x := &localEntry{entryExecution: t, lookup: q, policyRow: row, proofRow: p}
	return t.bindLocal(x)
}

// inspectIssuedDate 原单载荷不动，落实后仅按当前指令的业务日核查。
func (t *entryExecution) inspectIssuedDate(q perstore.Lookup) error {
	if !t.amendedDue.IsZero() {
		q.Day = t.registered.Instruction.EffectiveDay
	}
	return t.inspectIssued(q)
}

// bindLocal 只有与原单完全一致的批准件才能启动本地处理方。
func (t *entryExecution) bindLocal(x *localEntry) error {
	p, row := x.proofRow, x.policyRow
	if !x.corresponds() {
		return nil
	}
	t.local = x
	t.facts = EntryFacts{Service: true, Permanent: p.State == "CANCELLED", Evidence: orgDigest(row.ID, row.Digest)}
	t.facts.Arrived = p.State == "ARRIVED" && x.ready()
	return nil
}

// corresponds 将核准的组织、用工和工资组绑定到唯一的修订。
func (x *localEntry) corresponds() bool {
	p, d := x.proofRow, x.body.Data
	return p.Revision == fmt.Sprint(x.row.ID) && p.Org == p.Store && p.Company == x.record.CompanyKey && p.Relation == d.GetRelation() && p.Worksite == d.GetWorksiteKey() &&
		p.Position == d.GetPositionKey() && p.PayGroup == d.GetPayGroup() && p.Quota == d.GetQuotaKey() && p.Company == d.GetEmployerKey()
}

// ready 原材料校验独立于实际到岗，任一失败都不能执行。
func (x *localEntry) ready() bool {
	p, d := x.proofRow, x.body.Data
	org, err := per.PlatformID(p.Org)
	if err != nil || x.approvalUnit(x.lookup) != nil {
		return false
	}
	s := x.seat
	// 雇佣号取原始修订号作为企业内唯一来源，不能与人员永久编号混用。
	x.rows = perstore.OnboardRows{Tenant: x.row.TenantID, Book: x.row.BookID, Revision: x.row.ID, Day: x.lookup.Day, OrgID: int64(org), Company: p.Company,
		Relation: p.Relation, Status: p.Status, StaffNo: d.GetStaffNo(), EmploymentNo: fmt.Sprintf("E%d", x.row.ID), Segment: p.Segment, Worksite: p.Worksite,
		Zone: p.Zone, Position: p.Position, Share: s.Share, FTE: s.Amount, Quota: p.Quota, Occupancy: d.GetOccupancyKey(), PayGroup: p.PayGroup,
		Payor: p.Payor, Currency: p.Currency, Proof: x.employmentProof()}
	if x.issued == nil {
		x.person, err = x.lookup.EntryIdentity(x.ctx, x.Tx)
	}
	return err == nil && x.activePosition() && x.reserveUnit() == nil && x.coverage(x.body.Key) == nil
}

// employmentProof 终审按入职修订生成唯一生效键。职责政策允许同公司多人共用，不能用作个人凭据。
func (x *localEntry) employmentProof() string {
	if x.issued != nil {
		return x.current.Identity.EffectKey
	}
	return x.policyRow.ApprovalRef
}
