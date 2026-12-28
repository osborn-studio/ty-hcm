// 没有外部系统时只做系统内的人工核对和结果登记，不发送、不虚构对方回执。
package data

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ManualDeliveryCheck 人工核对登记依据，调用方已重验责任人和权限。
type ManualDeliveryCheck struct {
	DeliveryID
	Actor FollowupActor // 本次核实人
	Key   string        // 人工核对登记号
	Proof string        // 转人工核对的受控依据
	At    time.Time     // 受理时刻
}

// ManualDeliveryResult 人工取回或核对后的结果，没有真实尝试不能冒充下游已收。
type ManualDeliveryResult struct {
	DeliveryID
	Actor      FollowupActor // 本次核实人
	Key        string        // 人工核对结果登记号
	Proof      string        // 本次人工核对依据
	Result     string        // UNRESOLVED、NOT_RECEIVED、ACCEPTED、CLOSED 或 REJECTED
	ReceiptKey string        // 人工取回的逐项回执键
	ReceiptRef string        // 人工取回的受控回执
	At         time.Time     // 受理时刻
}

// MarkDeliveryManual 把已落库的投递意图转人工核对，绝不调用外部发送或查询。
func MarkDeliveryManual(ctx context.Context, tx *ent.Tx, q ManualDeliveryCheck) (DeliveryResult, error) {
	if tx == nil || !q.valid() {
		return DeliveryResult{}, roles.ErrInvalid
	}
	if err := lockStaffTenant(ctx, tx, q.Tenant); err != nil {
		return DeliveryResult{}, err
	}
	d, err := q.lock(ctx, tx)
	if err != nil {
		return DeliveryResult{}, err
	}
	return d.markManual(ctx, tx, q)
}

// valid 拒绝缺身份、缺依据或无法定位的请求。
func (q ManualDeliveryCheck) valid() bool {
	return q.Actor.valid() && validFollowupKey(q.Key) && perstore.FollowupRef(q.Proof) && !q.At.IsZero() &&
		q.Tenant > 0 && q.Book > 0 && q.Followup > 0
}

// markManual 终态不可回退，尚未真实尝试或仍在租约内的在途尝试不能被人工登记替代。
func (d lockedDelivery) markManual(ctx context.Context, tx *ent.Tx, q ManualDeliveryCheck) (DeliveryResult, error) {
	if d.row.Attempt == 0 || d.row.State == "SUCCESS" || d.row.LeaseUntil != nil && q.At.Before(*d.row.LeaseUntil) {
		return DeliveryResult{}, roles.ErrConflict
	}
	if d.row.State == "MANUAL" {
		return DeliveryResult{Action: "MANUAL"}, nil
	}
	// 转人工只记本地依据并释放租约，不执行任何对外动作。
	proof := manualProof(d, q.Actor, q.Key, map[string]any{"action": "MANUAL", "proof": q.Proof})
	if err := proof.record(ctx, tx); err != nil {
		return DeliveryResult{}, err
	}
	if err := d.update(tx).SetState("MANUAL").SetNextAt(q.At).ClearLeaseUntil().Exec(ctx); err != nil {
		return DeliveryResult{}, err
	}
	return DeliveryResult{Action: "MANUAL"}, d.handoff(ctx, tx, "MANUAL", "")
}

// RecordManualDeliveryResult 只登记人工核对结果；真实终态回执须已有实际尝试并按原确认规则回写。
func RecordManualDeliveryResult(ctx context.Context, tx *ent.Tx, q ManualDeliveryResult) (DeliveryResult, error) {
	if tx == nil || !q.valid() {
		return DeliveryResult{}, roles.ErrInvalid
	}
	if err := lockStaffTenant(ctx, tx, q.Tenant); err != nil {
		return DeliveryResult{}, err
	}
	d, err := q.lock(ctx, tx)
	if err != nil {
		return DeliveryResult{}, err
	}
	// 人工结果只能登记在无外部在途租约的人工核对项上。
	if d.row.State != "MANUAL" || d.row.LeaseUntil != nil {
		return DeliveryResult{}, roles.ErrConflict
	}
	return d.manualResult(ctx, tx, q)
}

// valid 人工结果必须保留依据和合法类别。
func (q ManualDeliveryResult) valid() bool {
	return q.Actor.valid() && validFollowupKey(q.Key) && perstore.FollowupRef(q.Proof) && !q.At.IsZero() &&
		q.Tenant > 0 && q.Book > 0 && q.Followup > 0 && manualResult(q.Result)
}

// manualResult 区分真实终态回执与仍待核实的人工记录。
func (d lockedDelivery) manualResult(ctx context.Context, tx *ent.Tx, q ManualDeliveryResult) (DeliveryResult, error) {
	// 人工核对依据独立于回执，终态也须保留人工办理命令与核对凭据。
	proof := manualProof(d, q.Actor, q.Key, map[string]any{"action": "RESULT", "result": q.Result, "proof": q.Proof})
	if err := proof.record(ctx, tx); err != nil {
		return DeliveryResult{}, err
	}
	if isManualTerminal(q.Result) {
		return d.manualTerminal(ctx, tx, q)
	}
	return DeliveryResult{Action: "MANUAL"}, nil
}

// manualTerminal 人工取回真实终态回执时复用既有确认、交接和结清规则。
func (d lockedDelivery) manualTerminal(ctx context.Context, tx *ent.Tx, q ManualDeliveryResult) (DeliveryResult, error) {
	if !perstore.FollowupRef(q.ReceiptKey) || !perstore.FollowupRef(q.ReceiptRef) || d.row.Attempt == 0 {
		return DeliveryResult{}, roles.ErrConflict
	}
	a := DeliveryAnswer{Actor: q.Actor, At: q.At, Authorized: true, Trusted: true,
		Receipt: perstore.DeliveryReceipt{Line: d.line, Attempt: d.row.Attempt, Result: q.Result, Key: q.ReceiptKey, Ref: q.ReceiptRef}}
	if a.decision(DeliveryLease{Line: d.line, Attempt: d.row.Attempt, Action: "CHECK"}) != q.Result {
		return DeliveryResult{}, roles.ErrConflict
	}
	return d.apply(ctx, tx, q.Result, a)
}

// manualProof 人工核对依据按指令与登记键去重，重复提交只回读原说明。
func manualProof(d lockedDelivery, actor FollowupActor, key string, basis map[string]any) dailyProof {
	sum := sha256.Sum256([]byte(d.line.Target + "\x00" + key))
	return dailyProof{item: d.item, actor: actor, kind: "MANUAL_CHECK", key: fmt.Sprintf("%x", sum), basis: basis}
}

// manualResult 只接受设计允许的人工结果类别。
func manualResult(result string) bool {
	switch result {
	case "UNRESOLVED", "NOT_RECEIVED", "ACCEPTED", "CLOSED", "REJECTED":
		return true
	}
	return false
}

// isManualTerminal 区分可确认终态与仅登记待查的人工结果。
func isManualTerminal(result string) bool {
	switch result {
	case "ACCEPTED", "CLOSED", "REJECTED":
		return true
	}
	return false
}
