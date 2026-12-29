// 逐用途撤权和最后用途判断。只使用 0055 受控结论，不在清除任务里推导日期。
package data

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperhold"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per"
)

// PurgeUse 逐份绑定实际企业和用途版本，不能把旧事项的结论套用到新项。
type PurgeUse struct {
	Tenant  int64 // 企业
	ID      int64 // 用途
	Version int64 // 版本
}

// PurgeDecision 由 0055 在当前事务一次核定全部用途。
type PurgeDecision uint8

const (
	PurgeKeep    PurgeDecision = iota + 1 // 仍有独立合法用途
	PurgeExpired                          // 可撤用并参加最后用途核对
	PurgePending                          // 未决先拒读，禁止删除
)

// PurgeClock 实现应将用途期限、争议、更正、恢复和其他工作统一批量核对。
type PurgeClock interface {
	Classify(context.Context, *ent.Tx, []PurgeUse) (map[PurgeUse]PurgeDecision, error)
}

// purgePlan 所有用途重核完成后才产生一次批量更新。
type purgePlan struct {
	revoke []PurgeUse // 仅本次需新封的用途
	ready  bool       // 已无任何保留事由
	mixed  bool       // 未保全的混件须整件封闭告警
}

// inspect 清除前再次锁定最新用途，含早先已关闭但新添暂缓的记录。
func (p *purgeTxn) inspect(ctx context.Context) (purgePlan, error) {
	rows, err := lockedUses(ctx, p.Tx, p.key.Tenant, []int64{p.key.ID})
	if err != nil || len(rows) == 0 {
		return purgePlan{}, errSecret
	}
	if p.archive != nil && (len(rows) != 1 || !archivedUse(rows[0]) || rows[0].DueAt.After(p.now)) {
		return purgePlan{}, errSecret
	}
	return p.inspectUses(ctx, rows)
}

// inspectUses 以同一批已锁定的用途核对暂缓、拆件及历史撤权。
func (p *purgeTxn) inspectUses(ctx context.Context, rows []*ent.HcmPerRetention) (purgePlan, error) {
	uses, ids := purgeUses(rows)
	// 一份用途可被多份跟进暂缓，旧事项办结不能覆盖未结的新事项。
	held, err := p.HcmPerHold.Query().Where(h.TenantID(p.key.Tenant), h.RetentionIDIn(ids...), h.EndedAtIsNil()).Exist(ctx)
	if err != nil {
		return purgePlan{}, errSecretFault
	}
	decisions, err := p.classifySource(ctx, rows, uses)
	if errors.Is(err, ErrPurgePending) {
		return purgePlan{}, ErrPurgePending
	}
	if err != nil || len(decisions) != len(rows) {
		return purgePlan{}, errSecret
	}
	// 仅首次封底需要核对零代历史。
	plan, err := (useRules{p.scope, p.key.Epoch}).evaluate(rows, decisions, held)
	if err == nil && plan.ready && p.key.Epoch == 0 {
		err = p.checkPrior(ctx, rows)
	}
	return plan, err
}

// purgeUses 只把本次锁定的用途定位传给期限计算方。
func purgeUses(rows []*ent.HcmPerRetention) ([]PurgeUse, []int64) {
	uses := make([]PurgeUse, len(rows))
	ids := make([]int64, len(rows))
	for i, row := range rows {
		uses[i] = PurgeUse{row.TenantID, row.ID, row.Version}
		ids[i] = row.ID
	}
	return uses, ids
}

// useRules 读和清除共用逐份判定，不以封读任务是否执行或成功作为允许依据。
type useRules struct {
	scope per.PurgeScope // 已核实的混件状态
	epoch int32          // 清除代次，业务读取只能在零代
}

// lockedUses 在资料锁之后一次按用途编号加锁，不跨事务缓存。
func lockedUses(ctx context.Context, tx *ent.Tx, tenant int64, ids []int64) ([]*ent.HcmPerRetention, error) {
	return orderedUses(tx, tenant, ids).ForUpdate().All(ctx)
}

// orderedUses 页面和清除必须使用相同的企业、用途集合及加锁顺序。
func orderedUses(tx *ent.Tx, tenant int64, ids []int64) *ent.HcmPerRetentionQuery {
	return tx.HcmPerRetention.Query().Where(u.TenantID(tenant), u.SecretIDIn(ids...)).Order(u.ByID())
}

// mixedDue 清单扫描不能提前封闭所有份额都仍在有效期的混件。
func (p useRules) mixedDue(rows []*ent.HcmPerRetention, decisions map[PurgeUse]PurgeDecision) bool {
	if p.scope.Mixed && !p.scope.Preserved {
		for _, row := range rows {
			if decisions[PurgeUse{row.TenantID, row.ID, row.Version}] != PurgeKeep {
				return true
			}
		}
	}
	return false
}

// evaluate 关闭记录永不重开。混件未拆清时连同仍需保全的份额一起禁止旧读。
func (p useRules) evaluate(rows []*ent.HcmPerRetention, decisions map[PurgeUse]PurgeDecision, held bool) (purgePlan, error) {
	plan := purgePlan{ready: p.scope.Ready() && !held, mixed: p.mixedDue(rows, decisions)}
	for _, row := range rows {
		k := PurgeUse{row.TenantID, row.ID, row.Version}
		d := decisions[k]
		open := row.State == "OPEN" && row.ClosedAt == nil
		if d < PurgeKeep || d > PurgePending || (!open && (row.State != "CLOSED" || row.ClosedAt == nil)) {
			return purgePlan{}, errSecret
		}
		// 未结与仍有效的用途均不允许擦除。删除阶段不得出现未封闭的新用途。
		if d != PurgeExpired || (open && p.epoch > 0) {
			plan.ready = false
		}
		if open && (d != PurgeKeep || plan.mixed) {
			plan.revoke = append(plan.revoke, k)
		}
	}
	return plan, nil
}

// revoke 一次撤回本次已锁定的用途，核实际影响行数，不重复升版。
func (p *purgeTxn) revoke(ctx context.Context, list []PurgeUse) error {
	ids := make([]int64, len(list))
	for i, v := range list {
		ids[i] = v.ID
	}
	n, err := p.HcmPerRetention.Update().Where(u.TenantID(p.key.Tenant), u.SecretID(p.key.ID), u.IDIn(ids...),
		u.State("OPEN"), u.ClosedAtIsNil()).SetState("CLOSED").SetClosedAt(p.now).AddVersion(1).Save(ctx)
	if err != nil || n != len(list) {
		return errSecretFault
	}
	return nil
}

// Seal 业务锁内关闭到期份额，只有最后用途结束才能封底件并生成清除代次。
func (r PurgeRepo) Seal(ctx context.Context, ref SecretRef) (per.PurgeKey, error) {
	k := per.PurgeKey{Tenant: ref.Tenant, ID: ref.ID, UID: ref.UID, Item: ref.Item}
	if r.WithLock == nil {
		return r.sealRef(ctx, k, ref.Version)
	}
	var out per.PurgeKey
	result := errSecret
	// 先锁不可变对象标识，再由后台保存期任务取企业锁。
	err := r.WithLock(ctx, k, func(c context.Context) error {
		out, result = r.sealRef(c, k, ref.Version)
		return result
	})
	if errors.Is(result, ErrPurgePending) {
		return per.PurgeKey{}, ErrPurgePending
	}
	if err != nil || result != nil {
		return per.PurgeKey{}, errSecret
	}
	return out, nil
}

// sealRef 仅库内密文可以没有外置对象删除互斥。
func (r PurgeRepo) sealRef(ctx context.Context, k per.PurgeKey, version int64) (per.PurgeKey, error) {
	p, err := r.locked(ctx, k)
	if err != nil {
		return per.PurgeKey{}, err
	}
	defer cleanup.Finish(p.Rollback)
	if p.row.ObjectKey != nil && r.WithLock == nil || p.row.Version != version || p.row.EraseState != "OPEN" && p.archive == nil {
		return per.PurgeKey{}, errSecret
	}
	plan, err := p.inspect(ctx)
	if err != nil {
		return per.PurgeKey{}, err
	}
	// 封闭失败时不得发出清除代次。
	if err = p.seal(ctx, plan); err != nil {
		return per.PurgeKey{}, err
	}
	return p.key, nil
}

// seal 无新增撤用且仍不可清时不重复记事件。
func (p *purgeTxn) seal(ctx context.Context, plan purgePlan) error {
	event := PurgeEvent{Stage: "CLOSED", Revoked: plan.revoke}
	if len(plan.revoke) > 0 && p.revoke(ctx, plan.revoke) != nil {
		return errSecretFault
	}
	if plan.ready {
		event.Stage = "SEALED"
		p.key.Epoch++
		return p.save(ctx, p.change().SetEraseState("SEALED").AddEraseEpoch(1), event)
	}
	if len(plan.revoke) == 0 {
		return nil
	}
	// 接办和逐日提醒由受控事件的消费方承接。
	if plan.mixed {
		event.Stage = "MIXED"
	}
	return p.save(ctx, nil, event)
}
