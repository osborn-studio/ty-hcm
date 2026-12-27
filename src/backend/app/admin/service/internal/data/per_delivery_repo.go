// 数据库事务只领取投递权和落回执，调用方必须在事务提交后才可访问下游。
package data

import (
	"context"
	"math"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// DeliveryID 一个受理账套中的一项逐日事项。
type DeliveryID struct {
	Tenant   int64 // 企业
	Book     int64 // 来源账
	Followup int64 // 逐日事项
}

// DeliveryClaim 外层在办理时核实范围、接收资格和下游能力。
type DeliveryClaim struct {
	DeliveryID
	At           time.Time // 当前时刻
	Until        time.Time // 排他租约截止
	Authorized   bool      // 当前经办及接收方均有权
	CanQuery     bool      // 支持查原键
	Deduplicates bool      // 接收方逐项去重
}

// DeliveryLease 一代领取只能执行指定的一个动作。
type DeliveryLease struct {
	Start time.Time // 领取时刻
	DeliveryID
	Line    perstore.DeliveryLine // 冻结的下游指令
	Action  string                // 发送、查询或人工
	Attempt int32                 // 本指令的实际发送代
	Version int64                 // 领取租约代
	Until   time.Time             // 失效时刻
}

// lockedDelivery 按企业、事项、投递的固定顺序取锁。
type lockedDelivery struct {
	item *ent.HcmPerFollowup   // 事项及当前版
	row  *ent.HcmPerDelivery   // 不可换键的投递
	line perstore.DeliveryLine // 下游识别依据
}

// job 后台只可借已落地的原指令进入企业锁。锁后再按原账重查同一任务与最新事项。
func (id DeliveryID) job(ctx context.Context, tx *ent.Tx) (lockedDelivery, error) {
	task, err := id.task(tx).Select(hcmperdelivery.FieldID, hcmperdelivery.FieldTenantID).Only(ctx)
	if err != nil {
		return lockedDelivery{}, err
	}
	if _, err = roles.LockPersonnelJob(ctx, tx, task, nil); err != nil {
		return lockedDelivery{}, err
	}
	d, err := id.lock(ctx, tx)
	// 锁前的指令被替换时禁止领取另一任务。
	if err == nil && d.row.ID != task.ID {
		return lockedDelivery{}, roles.ErrWorkSetChanged
	}
	return d, err
}

// task 只用持久的原账和逐日键定位投递。
func (id DeliveryID) task(tx *ent.Tx) *ent.HcmPerDeliveryQuery {
	return tx.HcmPerDelivery.Query().Where(hcmperdelivery.TenantID(id.Tenant), hcmperdelivery.BookID(id.Book),
		hcmperdelivery.Kind("HANDOFF"), hcmperdelivery.FollowupID(id.Followup))
}

// lock 调用方已持有企业锁，旧版也可供核对重发回执。
func (id DeliveryID) lock(ctx context.Context, tx *ent.Tx) (lockedDelivery, error) {
	f, err := tx.HcmPerFollowup.Query().Where(hcmperfollowup.TenantID(id.Tenant), hcmperfollowup.BookID(id.Book), hcmperfollowup.ID(id.Followup)).ForUpdate().Only(ctx)
	if err != nil {
		return lockedDelivery{}, err
	}
	return id.read(ctx, tx, f)
}

// read 投递目标、指令、摘要均取自持久行。
func (id DeliveryID) read(ctx context.Context, tx *ent.Tx, f *ent.HcmPerFollowup) (lockedDelivery, error) {
	d, err := id.task(tx).ForUpdate().Only(ctx)
	if err != nil {
		return lockedDelivery{}, err
	}
	source, key, err := perstore.FollowupKeys(f.ID)
	if err != nil || key != d.InstructionKey || followupID(d.RevisionID) != f.RevisionID {
		return lockedDelivery{}, roles.ErrConflict
	}
	line := perstore.DeliveryLine{Target: d.TargetRef, Instruction: key, Source: source, Digest: d.PayloadDigest, Edition: f.Edition, Period: followupPeriod(f)}
	return lockedDelivery{item: f, row: d, line: line}, nil
}

// ClaimDelivery 只有已提交的 SEND 租约可发送，MANUAL 表示本次不得执行。
func ClaimDelivery(ctx context.Context, tx *ent.Tx, q DeliveryClaim) (DeliveryLease, error) {
	q.At, q.Until = q.At.Truncate(time.Microsecond), q.Until.Truncate(time.Microsecond)
	if q.At.IsZero() || !q.At.Before(q.Until) {
		return DeliveryLease{}, roles.ErrInvalid
	}
	d, err := q.job(ctx, tx)
	if err != nil {
		return DeliveryLease{}, err
	}
	// 过期或空租约方可接手，终态不再授予操作权。
	if d.item.SupersededAt != nil || d.row.NextAt.After(q.At) || d.row.LeaseUntil != nil && q.At.Before(*d.row.LeaseUntil) {
		return DeliveryLease{}, roles.ErrConflict
	}
	action, err := perstore.DeliveryAction(d.row.State, q.Authorized, q.CanQuery, q.Deduplicates)
	if err != nil {
		return DeliveryLease{}, err
	}
	return d.claim(ctx, tx, q, action)
}

// claim 查询只换租约代，不能算作一次额外投递。
func (d lockedDelivery) claim(ctx context.Context, tx *ent.Tx, q DeliveryClaim, action string) (DeliveryLease, error) {
	l := DeliveryLease{Start: q.At, DeliveryID: q.DeliveryID, Line: d.line, Action: action, Attempt: d.row.Attempt, Version: d.row.Version + 1, Until: q.Until}
	state := "CHECKING"
	switch action {
	case "SEND":
		if l.Attempt == math.MaxInt32 {
			return DeliveryLease{}, roles.ErrConflict
		}
		state = "SENDING"
		l.Attempt++
	case "MANUAL":
		state, l.Until = "MANUAL", time.Time{}
	}
	// 只有领取写入和工作交接一起成功才交还动作。
	if err := d.reserve(ctx, tx, l, state); err != nil {
		return DeliveryLease{}, err
	}
	return l, nil
}

// reserve 领取后即使回写失败，也不能把未知结果当成未收。
func (d lockedDelivery) reserve(ctx context.Context, tx *ent.Tx, l DeliveryLease, state string) error {
	u := d.update(tx).SetState(state).SetAttempt(l.Attempt).SetNextAt(l.Start)
	if !l.Until.IsZero() {
		u.SetLeaseUntil(l.Until)
	} else {
		u.ClearLeaseUntil()
	}
	if err := u.Exec(ctx); err != nil {
		return err
	}
	return d.handoff(ctx, tx, handoffState(state), "")
}

// update 每笔状态变动须匹配领取时的身份、版本与状态。
func (d lockedDelivery) update(tx *ent.Tx) *ent.HcmPerDeliveryUpdateOne {
	r := d.row
	return tx.HcmPerDelivery.UpdateOneID(r.ID).Where(hcmperdelivery.Version(r.Version), hcmperdelivery.State(r.State),
		hcmperdelivery.TargetRef(r.TargetRef), hcmperdelivery.InstructionKey(r.InstructionKey), hcmperdelivery.PayloadDigest(r.PayloadDigest)).
		AddVersion(1)
}

// handoffState 发送及查询都属于工作交接的核验中。
func handoffState(state string) string {
	switch state {
	case "SENDING":
		return "CHECKING"
	case "SUCCESS":
		return "CONFIRMED"
	default:
		return state
	}
}

// handoff 报到事项没有工作交接，确认过的交接不得再改。
func (d lockedDelivery) handoff(ctx context.Context, tx *ent.Tx, state, ref string) error {
	if d.item.HandoffID == nil {
		return nil
	}
	// 核对原账、原事项和具体交接，不能把错配的零行更新当成重放。
	row, err := tx.HcmPerHandoff.Query().Where(hcmperhandoff.ID(*d.item.HandoffID), hcmperhandoff.TenantID(d.item.TenantID),
		hcmperhandoff.BookID(d.item.BookID), hcmperhandoff.FollowupID(d.item.ID)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return roles.ErrConflict
	}
	if err != nil || row.State == "CONFIRMED" {
		return err
	}
	return setHandoffState(ctx, row, state, ref)
}

// setHandoffState 只有未确认且版本未变的原行允许推进。
func setHandoffState(ctx context.Context, row *ent.HcmPerHandoff, state, ref string) error {
	u := row.Update().Where(hcmperhandoff.Version(row.Version), hcmperhandoff.State(row.State)).SetState(state).AddVersion(1)
	if ref != "" {
		u.SetReceiptRef(ref)
	}
	// 版本或状态变化需整笔回滚后重查。
	err := u.Exec(ctx)
	if ent.IsNotFound(err) {
		return roles.ErrConflict
	}
	return err
}
