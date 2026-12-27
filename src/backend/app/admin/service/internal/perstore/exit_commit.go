// 在同一原单和雇佣锁下定位确认范围，不能按申请人可见范围删减其他任职。
package perstore

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmperbasis"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// ExitWork 只包含本工作未被更正替代的历史和当前行。
type ExitWork struct {
	Exemption []string             `json:",omitempty"` // 当前主岗的免占原因密文摘要。
	Segments  []*ent.HcmPerSegment // 含提前结束的兼岗与支援。
	Seats     []*ent.HcmPerSeat    // 已退的片段不会二次释放。
	Basis     []*ent.HcmPerBasis   // 当前任职依据。
}

// Load 逐类批量加锁，后续判断和写入不逐项往返。
func (w *ExitWork) Load(ctx context.Context, tx *ent.Tx, j *ent.HcmPerEmployment) error {
	rows, err := tx.HcmPerSegment.Query().Where(s.TenantID(j.TenantID), s.EmploymentID(j.ID), s.ReplacedByIsNil()).Order(ent.Asc(s.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	w.Segments = rows
	// 只查同一雇佣的实占，不按人员号归并其他工作。
	w.Seats, err = tx.HcmPerSeat.Query().Where(u.TenantID(j.TenantID), u.SegmentIDIn(ids...), u.SupersededByIsNil()).Order(ent.Asc(u.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	w.Basis, err = tx.HcmPerBasis.Query().Where(b.TenantID(j.TenantID), b.SegmentIDIn(ids...)).Order(ent.Asc(b.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	return w.loadExemption(ctx, tx, j)
}

// ExitOrigin 来自当前执行、登记和原始提交绑定，不能传入另一份工作。
type ExitOrigin struct {
	Arrangement per.ExitArrangement // 最新批准截止。
	Submitter   flow.Actor          // 原经办提交人，已核对原始绑定。
	Execution   flow.Execution      // 锁定的原执行。
	At          time.Time           // 实际执行日。
	Aliases     map[string]string   // 自然人回避依据。
}

// source 使用数据库中的公司和员工身份。
func (v *LockedExit) origin(o ExitOrigin) exitSource {
	return exitSource{arrangement: o.Arrangement, submitter: o.Submitter, company: v.job.EmployerKey, employee: v.person,
		effect: o.Execution.Identity, basisDigest: o.Execution.Identity.InputDigest}
}

// ExitConfirmation 由授权的处理人发起，收权引用只能来自已核的本代投递。
type ExitConfirmation struct {
	ExitOrigin                        // 原指令。
	Signer      flow.Actor            // 确认人。
	Receipt     string                // 停权凭据。
	Assignments []orgfacts.Assignment // 原工作完整期间。
	Work        ExitWork              // 同次批量读取的事实。
}

// Confirm 复用确认规则，仅返回应收短的段及实际可释放的范围。
func (v *LockedExit) Confirm(c ExitConfirmation) (map[string]orgfacts.Period, map[string]orgfacts.Period, error) {
	if v.cut.CutAt == nil {
		return nil, nil, flow.ErrConflict
	}
	src := v.origin(c.ExitOrigin)
	q := exitConfirmation{source: src, signer: exitParty{actor: c.Signer, authorized: true}, version: c.Execution.Version}
	// 调用前已经对原始绑定和确认人逐项验权。
	d := exitDuty{current: src, checkedBinding: c.Submitter.BindingID, entitlement: "ACTIVE", at: c.At, aliases: c.Aliases}
	f := exitConfirmationView{duty: d, cut: exitCutReceipt{arrangement: c.Arrangement, at: *v.cut.CutAt, ref: c.Receipt}, assignments: c.Assignments, occupied: c.Work.occupied}
	plan, err := v.confirmation(q, f)
	return plan.ends, plan.release, err
}

// occupied 实占必须与任职号和原占用一致，已释放和免占不再重复退回。
func (w ExitWork) occupied(a orgfacts.Assignment, span orgfacts.Period) (bool, error) {
	found, used := false, false
	for _, r := range w.Seats {
		if r.SegmentNo != a.Segment {
			continue
		}
		if r.State != "USED" && r.State != "RELEASED" || r.OccupancyKey != a.Occupancy {
			return false, flow.ErrConflict
		}
		found = true
		if r.State == "USED" && (r.ValidUntil == nil || r.ValidUntil.Format(time.DateOnly) > span.From) {
			used = true
		}
	}
	// 免占也须有明确核准，不能将缺失当作零。
	for _, row := range w.Segments {
		if row.SegmentNo == a.Segment && (found && !row.SeatExempt || !found && w.approvedExempt(row)) {
			return used, nil
		}
	}
	return false, flow.ErrConflict
}
