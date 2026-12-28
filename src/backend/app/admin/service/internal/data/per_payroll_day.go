// 工资重签只读原交接、逐项回执和已采用依据，发现不同必须另行核准更正。
package data

import (
	"context"
	"encoding/json/v2"
	"strconv"

	"go-wind-admin/app/admin/service/internal/data/ent"
	evidence "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PayrollAdoption 返回原采用版的可核对键。差异标志本身没有更正权限。
type PayrollAdoption struct {
	Followup int64 // 原逐日事项
	Handoff  int64 // 受理该指令的工作交接
	Edition  int64 // 已采用日版次
	Version  int64 // 当前事项并发版本
	Closed   bool  // 下游另有结清依据
	Changed  bool  // 新旧核准引用存在差异
}

// ReviewPayrollDay 在已核授权和原片、持有企业锁的事务中调用。一次只核一个实际工作日。
func ReviewPayrollDay(ctx context.Context, tx *ent.Tx, q FollowupRequest, current string) (PayrollAdoption, error) {
	if tx == nil || !q.valid() || q.routing() != "WORK" || q.Resume || !perstore.FollowupRef(current) {
		return PayrollAdoption{}, roles.ErrInvalid
	}
	if q.Source.Kind != "PAY" && q.Source.Kind != "PAID" {
		return PayrollAdoption{}, roles.ErrInvalid
	}
	days, err := q.Source.Days(q.Period, q.Zone)
	if err != nil || len(days) != 1 || days[0].From == nil {
		return PayrollAdoption{}, roles.ErrInvalid
	}
	// 不从月件、原修订或同名人员推断采用。
	d, err := q.payrollDelivery(ctx, tx, days[0])
	if err != nil {
		return PayrollAdoption{}, err
	}
	if err = d.payrollReceipt(ctx, tx); err != nil {
		return PayrollAdoption{}, err
	}
	f := d.item
	return PayrollAdoption{Followup: f.ID, Handoff: *f.HandoffID, Edition: f.Edition, Version: f.Version, Closed: f.Status == "CLOSED", Changed: f.ProofRef != current}, nil
}

// payrollDelivery 复用跟进原账、前件与旧件覆盖检查，不进入新增或重投分支。
func (q FollowupRequest) payrollDelivery(ctx context.Context, tx *ent.Tx, day perstore.FollowupDay) (lockedDelivery, error) {
	if err := q.verifyWork(ctx, tx); err != nil {
		return lockedDelivery{}, err
	}
	// 与登记一致，经办本人兼任时补齐省略的身份。显式原件按冻结摘要验证，不用现绑替代。
	if q.OwnerMember == q.Actor.Member && q.OwnerBinding == 0 && q.OwnerKey == "" {
		q.OwnerBinding, q.OwnerKey = q.Actor.Binding, q.Actor.Key
	}
	h, err := q.readLedger(ctx, tx)
	if err != nil {
		return lockedDelivery{}, err
	}
	if err = q.checkLegacy(ctx, tx, []perstore.FollowupDay{day}); err != nil {
		return lockedDelivery{}, err
	}
	return h.adoptedDay(ctx, tx, q, day)
}

// adoptedDay 只能认领当前仍有效的同一日、同一版，不复活旧版。
func (h followupLedger) adoptedDay(ctx context.Context, tx *ent.Tx, q FollowupRequest, day perstore.FollowupDay) (lockedDelivery, error) {
	next, id, err := q.nextDay(day, h)
	if err != nil || next != nil || id <= 0 {
		return lockedDelivery{}, roles.ErrConflict
	}
	d, err := (DeliveryID{Tenant: q.Source.TenantID, Book: q.BookID, Followup: id}).lock(ctx, tx)
	if err != nil {
		return lockedDelivery{}, err
	}
	if !q.samePayrollDay(day, d, h) {
		return lockedDelivery{}, roles.ErrConflict
	}
	return d, nil
}

// samePayrollDay 按实际区间、来源键和回执逐一核实。拒收同样会有成功投递记录。
func (q FollowupRequest) samePayrollDay(day perstore.FollowupDay, d lockedDelivery, h followupLedger) bool {
	f, r := d.item, d.row
	if f.SupersededAt != nil || f.FromDay == nil || f.UntilDay == nil || !day.From.Equal(*f.FromDay) || !day.Until.Equal(*f.UntilDay) {
		return false
	}
	if !adoptedPayrollState(f) {
		return false
	}
	if r.State != "SUCCESS" || r.ReceiptRef == nil || r.ReceiptKey == nil || !q.samePayload(f, r) {
		return false
	}
	// 逐日交接另有自己的行号，不能用跟进号充当交接号。
	row := h.handoffs[followupID(f.HandoffID)]
	return row != nil && row.State == "CONFIRMED" && row.ReceiptRef != nil && *row.ReceiptRef == *r.ReceiptRef && q.matchesPayrollHandoff(row, d)
}

// adoptedPayrollState 结清日期和现行状态必须一致，拒收不能当成采用。
func adoptedPayrollState(f *ent.HcmPerFollowup) bool {
	return f.Status == "ACCEPTED" && f.ClosedAt == nil || f.Status == "CLOSED" && f.ClosedAt != nil
}

// matchesPayrollHandoff 结清、单发和已单发后的核准差额严格分开。
func (q FollowupRequest) matchesPayrollHandoff(row *ent.HcmPerHandoff, d lockedDelivery) bool {
	kind := q.Source.Kind
	if kind == "PAY" {
		kind = "SETTLEMENT"
	}
	var paid int64
	if q.Change != nil && q.Change.PaidBasis > 0 {
		kind, paid = "ADJUST", q.Change.PaidBasis
	}
	// 受控载荷取自原件或已核准差异，不能借用其他交接。
	return row.FormatCode == "PER_DAY" && row.Kind == kind && followupID(row.PaidBasisID) == paid && row.BookID == q.BookID && row.RevisionID == q.RevisionID &&
		followupID(row.EmploymentID) == q.EmploymentID && followupID(row.FollowupID) == d.item.ID && row.OwnerKey == strconv.FormatInt(q.OwnerMember, 10) &&
		row.PeriodKey == d.line.Period && row.InstructionKey == d.line.Instruction && row.SourceItem == d.line.Source && row.PayloadRef == q.payload(d.line.Period)
}

// payrollReceipt 任何版本存在待核更正都先阻断，已收后另行结清须再核第二份证明。
func (d lockedDelivery) payrollReceipt(ctx context.Context, tx *ent.Tx) error {
	pending, err := pendingForDay(ctx, tx, d.item)
	if err != nil {
		return err
	}
	if pending != nil {
		return roles.ErrConflict
	}
	// 先核对原确认，不能用后补凭据替换首次采用证明。
	a, err := d.receiptEvidence(ctx, tx, "RECEIPT")
	if err != nil {
		return err
	}
	if a.Key != *d.row.ReceiptKey || a.Ref != *d.row.ReceiptRef {
		return roles.ErrConflict
	}
	return d.payrollClosure(ctx, tx, a)
}

// payrollClosure 原指令已接受但未结清不能按已发放处理。
func (d lockedDelivery) payrollClosure(ctx context.Context, tx *ent.Tx, a perstore.DeliveryReceipt) error {
	if a.Result == d.item.Status {
		return nil
	}
	if a.Result != "ACCEPTED" || d.item.Status != "CLOSED" {
		return roles.ErrConflict
	}
	closed, err := d.receiptEvidence(ctx, tx, "SETTLEMENT")
	if err != nil {
		return err
	}
	if closed.Key == a.Key || closed.Result != "CLOSED" {
		return roles.ErrConflict
	}
	return nil
}

// receiptEvidence 从持久回执重建完整指令，使用投递模块的原始逐项键和摘要算法。
func (d lockedDelivery) receiptEvidence(ctx context.Context, tx *ent.Tx, kind string) (perstore.DeliveryReceipt, error) {
	f := d.item
	p, err := tx.HcmPerEvidence.Query().Where(evidence.TenantID(f.TenantID), evidence.BookID(f.BookID), evidence.FollowupID(f.ID),
		evidence.RevisionID(f.RevisionID), evidence.Edition(f.Edition), evidence.ProofKind(kind)).Only(ctx)
	if err != nil {
		return perstore.DeliveryReceipt{}, err
	}
	r, valid := d.payrollAnswer(p)
	if !valid {
		return perstore.DeliveryReceipt{}, roles.ErrConflict
	}
	// 必须有实际发送代和相同指令的原始证明。
	ok, err := d.proof(DeliveryAnswer{Receipt: r}, kind).matches(ctx, tx)
	if err != nil {
		return perstore.DeliveryReceipt{}, err
	}
	if !ok {
		return perstore.DeliveryReceipt{}, roles.ErrConflict
	}
	return r, nil
}

// payrollAnswer 不使用从外部填入的成功标志。
func (d lockedDelivery) payrollAnswer(p *ent.HcmPerEvidence) (perstore.DeliveryReceipt, bool) {
	var a struct {
		Receipt perstore.DeliveryReceipt `json:"receipt"` // 单日受信接收凭据
	}
	if json.Unmarshal(p.Basis, &a, json.RejectUnknownMembers(true)) != nil {
		return perstore.DeliveryReceipt{}, false
	}
	r := a.Receipt
	return r, r.Line == d.line && r.Attempt == d.row.Attempt && r.Decision("CHECK") == r.Result
}
