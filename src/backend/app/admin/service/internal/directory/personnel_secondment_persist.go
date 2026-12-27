// 支援只登记共享名额的批准引用，兼职独立转实，全部引用和审计共同提交。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// reviewDestination 两侧均在送审、批准和生效时重新核对。
func (x *transferChange) reviewDestination(end time.Time) error {
	n, err := x.prepareReceiving()
	if err != nil {
		return err
	}
	x.next = n
	if !end.IsZero() {
		n.rows.Until = &end
	}
	if !n.activePosition() || n.additionalCoverage(x.job) != nil {
		return roles.ErrConflict
	}
	// 支援不能申请第二份实占。
	if x.proof.Axis == "PART_TIME" && x.row.FlowRuleID != nil {
		if err = n.reserveUnit(); err != nil {
			return roles.ErrConflict
		}
	}
	return nil
}

// additionalCoverage 在全部任职日核查实际组织和接收依据。
func (n *localEntry) additionalCoverage(job *ent.HcmPerEmployment) error {
	plan, err := n.organization()
	if err != nil {
		return err
	}
	links, err := n.bookLinks()
	if err != nil {
		return err
	}
	a := n.assignment(fmt.Sprint(job.PersonID))
	a.Kind = n.body.Term.Axis
	a.Period = rosterSpan(n.rows.Day, n.rows.Until)
	// 派出任职由原事实核对，这里仅验证接收范围。
	p := per.CoveragePlan{Org: plan, Business: "HR", Books: links, Duties: n.duties(a)}
	p.Terms = []per.EmploymentWindow{{Tenant: uint32(job.TenantID), Person: a.Person, Employer: job.EmployerKey, Employment: job.EmploymentNo,
		Period: rosterSpan(job.ValidFrom, job.ValidUntil), Proof: job.RelationProof}}
	return p.CheckAdditional(n.segmentBasis(a, plan.Zone))
}

// persistAdditional 不结束原职，原职职责和名额继续生效。
func (x *transferChange) persistAdditional(log *changeBatch) error {
	if x.next == nil || x.proof.Axis == "SECONDMENT" && x.next.rows.Until == nil {
		return ErrConflict
	}
	var parent *int64
	if x.proof.Axis == "SECONDMENT" {
		parent = &x.segment.ID
	}
	// 变更事件与实际任职在同一事务中登记。
	x.next.rows.EventID = log.event
	segment, err := x.next.rows.InsertAdditional(x.ctx, x.Tx, x.job.ID, parent)
	if err != nil {
		return err
	}
	return x.recordAdditional(log, segment, parent != nil)
}

// recordAdditional 兼职按有限占用处理，支援仅记录本段与接收依据。
func (x *transferChange) recordAdditional(log *changeBatch, segment int64, shared bool) error {
	changes := entryChanges{localEntry: x.next, changeBatch: log}
	if !shared {
		return changes.acceptTransfer(segment)
	}
	if err := changes.writeBasis(segment); err != nil {
		return err
	}
	changes.add("SEGMENT", segment, 1)
	return x.Tx.HcmPerChange.CreateBulk(log.changes...).Exec(x.ctx)
}

// holdUntil 只有已核准的兼职才建立有限期限的预占。
func (t *approvalTicket) holdUntil() (*time.Time, error) {
	if t.body.Term == nil || t.body.Term.Axis != "PART_TIME" {
		return nil, nil
	}
	end, err := additionalEnd(*t.body.Term)
	if end.IsZero() {
		return nil, err
	}
	return &end, err
}
