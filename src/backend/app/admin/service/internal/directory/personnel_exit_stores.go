// 离职收短的是同一工作实际覆盖的全部副岗，历史已结束的记录仅查起日。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"time"
)

// exitJobNumbers 只收集离职工作，不扩大其他原单的读集。
func exitJobNumbers(all []*approvalTicket) []string {
	var numbers []string
	for _, t := range all {
		if p := t.body.Term; p != nil && p.Axis == "EXIT" {
			numbers = append(numbers, p.Job)
		}
	}
	return numbers
}

// attachExitStores 审批池和工作台共用批量加载，绝不按候选人逐个查店。
func (x *workSession) attachExitStores(all []*approvalTicket) error {
	numbers := exitJobNumbers(all)
	if len(numbers) == 0 {
		return nil
	}
	jobs, err := x.Tx.HcmPerEmployment.Query().Where(j.TenantID(int64(x.Actor.TenantID)), j.EmploymentNoIn(numbers...)).Select(j.FieldID, j.FieldEmploymentNo).All(x.ctx)
	if err != nil {
		return err
	}
	// 工作键由企业内雇佣号确定，不按员工或公司合并。
	byJob, err := x.extraExitSegments(jobs)
	if err != nil {
		return err
	}
	for _, t := range all {
		if p := t.body.Term; p != nil && p.Axis == "EXIT" {
			t.exitSegments = byJob[p.Job]
		}
	}
	return nil
}

// extraExitSegments 已实际开始的兼岗和支援仍可能需要追溯缩短。
func (x *workSession) extraExitSegments(jobs []*ent.HcmPerEmployment) (map[string][]*ent.HcmPerSegment, error) {
	ids := make([]int64, 0, len(jobs))
	numbers := map[int64]string{}
	for _, job := range jobs {
		ids = append(ids, job.ID)
		numbers[job.ID] = job.EmploymentNo
	}
	rows, err := x.Tx.HcmPerSegment.Query().Where(s.TenantID(int64(x.Actor.TenantID)), s.EmploymentIDIn(ids...), s.ReplacedByIsNil(), s.KindIn("SECONDMENT", "PART_TIME")).Order(ent.Asc(s.FieldID)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	// 原段的自然止日不因批准离职而改动。
	out := map[string][]*ent.HcmPerSegment{}
	for _, row := range rows {
		k := numbers[row.EmploymentID]
		out[k] = append(out[k], row)
	}
	return out, nil
}

// exitSidePermit 同一动作对每个受影响的门店分别授权，委托双方各查一次。
func (t *approvalTicket) exitSidePermit(m *scopeproof.Colleague, q policy.Request) bool {
	for _, r := range t.exitSegments {
		if r.ValidUntil != nil && r.ValidUntil.Format(time.DateOnly) <= q.Date {
			continue
		}
		key := fmt.Sprint(r.OrgID)
		if key != t.body.Store && !t.exitStore(workActor(m), q, key) {
			return false
		}
	}
	return true
}

// reviewExitSegments 不把有效的兼岗和支援当成转店冲突，晚于末日的开始则拒绝。
func (v *termChange) reviewExitSegments() error {
	// 未登记旧入口只支持原主岗派发，保留原来对跨截止副岗的拒绝。
	if v.owners == nil && v.body.IssuedExit == "" {
		return v.leaving.dependencies()
	}
	rows, err := v.extraExitSegments([]*ent.HcmPerEmployment{v.job})
	if err != nil {
		return err
	}
	v.exitSegments = rows[v.job.EmploymentNo]
	for _, r := range v.exitSegments {
		if !r.ValidFrom.Before(v.q.Day) {
			return ErrConflict
		}
	}
	// 建稿时尚无可装配的原单，实际发起人也要核副店。
	if v.row == nil && !v.permit(v.me, "entry", "submit", "DRAFT") {
		return ErrForbidden
	}
	return v.leaving.occupied()
}
