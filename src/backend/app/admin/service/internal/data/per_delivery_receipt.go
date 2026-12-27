// 本地回写按原指令与租约代判别，外部结果与交接确认、事项状态及证据一起提交。
package data

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DeliveryAnswer 受信来源与办理授权均由接入层当次核实。
type DeliveryAnswer struct {
	Actor      FollowupActor            // 当前经办
	At         time.Time                // 落库核实时刻
	Authorized bool                     // 锁内重验的办理和接收资格
	Trusted    bool                     // 已经核实下游身份
	Receipt    perstore.DeliveryReceipt // 单一事项回执
}

// DeliveryResult 仅通知调用方复核该日暂缓，实际清除还需核全量用途。
type DeliveryResult struct {
	Action  string // 已提交的处理结论
	Recheck bool   // 本次新结清，允许重算
}

// ApplyDeliveryReceipt 事务提交未知时先读本地原证明，旧租约不得推进新状态。
func ApplyDeliveryReceipt(ctx context.Context, tx *ent.Tx, l DeliveryLease, a DeliveryAnswer) (DeliveryResult, error) {
	if !a.Actor.valid() || a.At.IsZero() {
		return DeliveryResult{}, roles.ErrInvalid
	}
	d, err := l.job(ctx, tx)
	if err != nil {
		return DeliveryResult{}, err
	}
	if d.row.State == "SUCCESS" {
		return d.replay(ctx, tx, a)
	}
	// 未到、过期或冒用的租约只提示回查，不能解除暂缓。
	if !d.current(l, a.At) {
		return DeliveryResult{Action: "CHECK"}, nil
	}
	return d.apply(ctx, tx, a.decision(l), a)
}

// apply 按原租约核对结果分开处理暂缓和终态。
func (d lockedDelivery) apply(ctx context.Context, tx *ent.Tx, action string, a DeliveryAnswer) (DeliveryResult, error) {
	if action == "MANUAL" || action == "CHECK" {
		return d.deferResult(ctx, tx, action, a)
	}
	// 允许重投的未收证明也会推进指令，必须与终态和结清证明共用逐项键。
	used, err := d.receiptUsed(ctx, tx, a)
	if err != nil {
		return DeliveryResult{}, err
	}
	if used {
		return d.deferResult(ctx, tx, "MANUAL", a)
	}
	if action == "RETRY" {
		return d.deferResult(ctx, tx, action, a)
	}
	return d.confirm(ctx, tx, a)
}

// current 租约按数据库时刻半开比较，发送权与查询权不可互换。
func (d lockedDelivery) current(l DeliveryLease, at time.Time) bool {
	r := d.row
	if r.LeaseUntil == nil || r.NextAt.After(at) || !at.Before(*r.LeaseUntil) || !r.LeaseUntil.Equal(l.Until) {
		return false
	}
	if r.Version != l.Version || r.Attempt != l.Attempt || l.Line != d.line || d.item.SupersededAt != nil {
		return false
	}
	return r.State == "SENDING" && l.Action == "SEND" || r.State == "CHECKING" && l.Action == "CHECK"
}

// decision 单项身份不符或失权不能沿用上次核验结论。
func (a DeliveryAnswer) decision(l DeliveryLease) string {
	if !a.Authorized || !a.Trusted || a.Receipt.Line != l.Line || a.Receipt.Attempt != l.Attempt {
		return "MANUAL"
	}
	return a.Receipt.Decision(l.Action)
}

// deferResult 不确定时只允许按原键核实，核实未收也须留下关闭凭据。
func (d lockedDelivery) deferResult(ctx context.Context, tx *ent.Tx, action string, a DeliveryAnswer) (DeliveryResult, error) {
	state := "CHECKING"
	switch action {
	case "MANUAL":
		state = "MANUAL"
	case "RETRY":
		state = "PENDING"
		proof := d.proof(a, "NOT_RECEIVED")
		if err := proof.record(ctx, tx); err != nil {
			return DeliveryResult{}, err
		}
	}
	// 交还旧租约，下一次领取须重新重验资格。
	if err := d.update(tx).SetState(state).SetNextAt(a.At).ClearLeaseUntil().Exec(ctx); err != nil {
		return DeliveryResult{}, err
	}
	return DeliveryResult{Action: action}, d.handoff(ctx, tx, state, "")
}

// proof 证明键列短于下游回执键，按原始逐项键摘要去重并在依据里保留原值。
func (d lockedDelivery) proof(a DeliveryAnswer, kind string) dailyProof {
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(d.line.Target+"\x00"+a.Receipt.Key)))
	return dailyProof{item: d.item, actor: a.Actor, kind: kind, key: key, basis: map[string]any{"receipt": a.Receipt}}
}

// replay 成功提交后只比对原证据，不能在重放时追加缺失的下游回执。
func (d lockedDelivery) replay(ctx context.Context, tx *ent.Tx, a DeliveryAnswer) (DeliveryResult, error) {
	manual := DeliveryResult{Action: "MANUAL"}
	if !a.Trusted || !a.Authorized || a.Receipt.Line != d.line {
		return manual, nil
	}
	proof := d.proof(a, "RECEIPT")
	matches, err := proof.matches(ctx, tx)
	if err != nil || !matches {
		return manual, err
	}
	return DeliveryResult{Action: "REPLAY"}, nil
}

// matches 只接受原始回执内容一致的重放。
func (p dailyProof) matches(ctx context.Context, tx *ent.Tx) (bool, error) {
	raw, err := json.Marshal(p.basis)
	if err != nil {
		return false, err
	}
	f := p.item
	return tx.HcmPerEvidence.Query().Where(hcmperevidence.TenantID(f.TenantID), hcmperevidence.BookID(f.BookID),
		hcmperevidence.FollowupID(f.ID), hcmperevidence.ProofKind(p.kind), hcmperevidence.ProofKey(p.key),
		hcmperevidence.Digest(fmt.Sprintf("%x", sha256.Sum256(raw)))).Exist(ctx)
}

// confirm 同目标同逐项回执键只允许一个指令受理。
func (d lockedDelivery) confirm(ctx context.Context, tx *ent.Tx, a DeliveryAnswer) (DeliveryResult, error) {
	r := a.Receipt
	// 只有原指令真实终态可确认，拒收也保留实际回执。
	u := d.update(tx).SetState("SUCCESS").SetReceiptKey(r.Key).SetReceiptRef(r.Ref).ClearLeaseUntil()
	if err := u.Exec(ctx); err != nil {
		return DeliveryResult{}, err
	}
	if err := d.handoff(ctx, tx, "CONFIRMED", r.Ref); err != nil {
		return DeliveryResult{}, err
	}
	return d.finish(ctx, tx, a, "RECEIPT")
}

// finish 受理不等同结清，拒收仍有未结事项。
func (d lockedDelivery) finish(ctx context.Context, tx *ent.Tx, a DeliveryAnswer, kind string) (DeliveryResult, error) {
	if err := d.proof(a, kind).record(ctx, tx); err != nil {
		return DeliveryResult{}, err
	}
	f := d.item
	u := tx.HcmPerFollowup.UpdateOneID(f.ID).Where(hcmperfollowup.Version(f.Version), hcmperfollowup.SupersededAtIsNil()).AddVersion(1)
	// 原指令拒收时保留未结，确认承接不得填结清时间。
	switch a.Receipt.Result {
	case "CLOSED":
		u.SetStatus("CLOSED").SetClosedAt(a.At)
	case "ACCEPTED":
		u.SetStatus("ACCEPTED")
	case "REJECTED":
		u.SetStatus("PENDING")
	}
	if err := u.Exec(ctx); err != nil {
		return DeliveryResult{}, err
	}
	return d.conclusion(ctx, tx, a.Receipt.Result)
}

// conclusion 即便原指令已结清，也不得解除待核更正的暂缓。
func (d lockedDelivery) conclusion(ctx context.Context, tx *ent.Tx, result string) (DeliveryResult, error) {
	out := DeliveryResult{Action: result}
	if result != "CLOSED" {
		return out, nil
	}
	pending, err := pendingForDay(ctx, tx, d.item)
	out.Recheck = err == nil && pending == nil
	return out, err
}

// VerifyDeliverySettlement 对已确认承接的原指令另核结清证明，不改交接及投递。
func VerifyDeliverySettlement(ctx context.Context, tx *ent.Tx, id DeliveryID, a DeliveryAnswer) (DeliveryResult, error) {
	if !a.Actor.valid() || a.At.IsZero() {
		return DeliveryResult{}, roles.ErrInvalid
	}
	d, err := id.job(ctx, tx)
	if err != nil {
		return DeliveryResult{}, err
	}
	if !d.settlementMatches(a) {
		return DeliveryResult{Action: "MANUAL"}, nil
	}
	return d.settle(ctx, tx, a)
}

// settle 旧版同结果只读，不能借新凭据重开或覆盖已确认回执。
func (d lockedDelivery) settle(ctx context.Context, tx *ent.Tx, a DeliveryAnswer) (DeliveryResult, error) {
	if d.item.Status != "ACCEPTED" || d.item.SupersededAt != nil {
		same, e := d.proof(a, "SETTLEMENT").matches(ctx, tx)
		if same {
			return DeliveryResult{Action: "REPLAY"}, nil
		}
		return DeliveryResult{Action: "MANUAL"}, e
	}
	used, err := d.receiptUsed(ctx, tx, a)
	if err != nil || used {
		return DeliveryResult{Action: "MANUAL"}, err
	}
	return d.finish(ctx, tx, a, "SETTLEMENT")
}

// settlementMatches 独立结清证明与原受理回执不得共用逐项凭据。
func (d lockedDelivery) settlementMatches(a DeliveryAnswer) bool {
	if d.row.State != "SUCCESS" || d.row.ReceiptKey == nil || *d.row.ReceiptKey == a.Receipt.Key {
		return false
	}
	l := DeliveryLease{Line: d.line, Attempt: d.row.Attempt, Action: "CHECK"}
	return a.decision(l) == "CLOSED"
}

// receiptUsed 在企业锁内统一核对终态回执、未收和后补结清证明，逐项键按接收方隔离。
func (d lockedDelivery) receiptUsed(ctx context.Context, tx *ent.Tx, a DeliveryAnswer) (bool, error) {
	used, err := tx.HcmPerDelivery.Query().Where(hcmperdelivery.TenantID(d.row.TenantID),
		hcmperdelivery.TargetRef(d.row.TargetRef), hcmperdelivery.ReceiptKey(a.Receipt.Key)).Exist(ctx)
	if err != nil || used {
		return used, err
	}
	p := d.proof(a, "SETTLEMENT")
	// 未收与结清凭据都按目标和逐项键生成摘要，不限于本条明细。
	return tx.HcmPerEvidence.Query().Where(hcmperevidence.TenantID(d.row.TenantID),
		hcmperevidence.ProofKindIn(p.kind, "NOT_RECEIVED"), hcmperevidence.ProofKey(p.key)).Exist(ctx)
}
