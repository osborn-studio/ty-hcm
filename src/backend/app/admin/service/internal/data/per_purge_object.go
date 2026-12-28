// 库内原文与清除回执同事务。外置对象先提交删除意图，失去结果时只能查询原版本。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/per"
)

// Prepare 必须由已持同会话对象锁的任务调用。再次提交同一代次绝不重复发送。
func (r PurgeRepo) Prepare(ctx context.Context, k per.PurgeKey) (per.PurgeOrder, error) {
	if k.Epoch <= 0 {
		return per.PurgeOrder{}, errSecret
	}
	p, err := r.locked(ctx, k)
	if err != nil {
		return per.PurgeOrder{}, err
	}
	defer cleanup.Finish(p.Rollback)
	// 查询和核销既有意图不会造成新的物理删除。
	switch p.row.EraseState {
	case "PURGED":
		return per.PurgeOrder{Key: k, Action: per.PurgeDone, Replay: true}, nil
	case "DELETING":
		return p.order(per.PurgeCheck)
	case "SEALED":
		return p.prepare(ctx)
	}
	return per.PurgeOrder{}, errSecret
}

// prepare 最后一次完整复核通过才清库内原文，或登记外删意图。
func (p *purgeTxn) prepare(ctx context.Context) (per.PurgeOrder, error) {
	plan, err := p.inspect(ctx)
	if err != nil || !plan.ready || !p.uniqueObject(ctx) {
		return per.PurgeOrder{}, errSecret
	}
	// 根据载体互斥约束，仅无外置定位时才可在库内直接清除。
	if p.row.ObjectKey == nil {
		if err = p.erase(ctx); err != nil {
			return per.PurgeOrder{}, err
		}
		return per.PurgeOrder{Key: p.key, Action: per.PurgeDone}, nil
	}
	return p.issue(ctx)
}

// issue 将外删授权与清除回执分开提交。
func (p *purgeTxn) issue(ctx context.Context) (per.PurgeOrder, error) {
	order, err := p.order(per.PurgeSend)
	if err != nil {
		return per.PurgeOrder{}, err
	}
	// 每次投递持久化后才能外删，不在失败路径返回可用指令。
	if err = p.save(ctx, p.change().SetEraseState("DELETING"), PurgeEvent{Stage: "DELETING"}); err != nil {
		return per.PurgeOrder{}, err
	}
	order.Version++
	return order, nil
}

// order 仅允许经过确证的不可复用版本键，来源是已锁原行。
func (p *purgeTxn) order(action per.PurgeAction) (per.PurgeOrder, error) {
	row := p.row
	if row.ObjectKey == nil || *row.ObjectKey == "" || !digestCode.MatchString(row.Digest) || p.scope.Size == 0 {
		return per.PurgeOrder{}, errSecret
	}
	return per.PurgeOrder{Key: p.key, Version: row.Version, Object: *row.ObjectKey, Digest: row.Digest, Size: p.scope.Size, Action: action}, nil
}

// match 拒绝错版本、错摘要、载体错配以及旧请求迟到的处理结果。
func (p *purgeTxn) match(order per.PurgeOrder) bool {
	current, err := p.order(order.Action)
	return err == nil && p.row.EraseState == "DELETING" && current == order &&
		(order.Action == per.PurgeSend || order.Action == per.PurgeCheck)
}

// BeforeSend 登记意图后重取企业及对象锁，核实水位包含本次意图且没有新增暂缓。
func (r PurgeRepo) BeforeSend(ctx context.Context, order per.PurgeOrder) error {
	if order.Action != per.PurgeSend || order.Key.Epoch <= 0 {
		return errSecret
	}
	p, err := r.locked(ctx, order.Key)
	if err != nil {
		return err
	}
	defer cleanup.Finish(p.Rollback)
	if p.objectCleared {
		return ErrPurgePending
	}
	if !p.match(order) {
		return errSecret
	}
	// 之前的判断不能替代此刻的用途状态。
	plan, err := p.inspect(ctx)
	if err != nil || !plan.ready || !p.uniqueObject(ctx) {
		return errSecret
	}
	return nil
}

// Confirm 仅处理确证的实际结果，未知状态留在原投递版。后到争议不能复活已消失的载体。
func (r PurgeRepo) Confirm(ctx context.Context, order per.PurgeOrder, result per.PurgeResult) error {
	if order.Key.Epoch <= 0 || (result != per.PurgeAbsent && result != per.PurgeRefused) {
		return errSecret
	}
	p, err := r.locked(ctx, order.Key)
	if err != nil {
		return err
	}
	defer cleanup.Finish(p.Rollback)
	if !p.match(order) {
		return errSecret
	}
	// 一份回执只能核销当前投递。
	if result == per.PurgeAbsent {
		return p.erase(ctx)
	}
	if p.objectCleared {
		return ErrPurgePending
	}
	// 只在旧请求已封止且证实没有删除时允许下次从封闭状态重判。
	return p.save(ctx, p.change().SetEraseState("SEALED"), PurgeEvent{Stage: "REFUSED"})
}

// erase 仅清除载体。保留原身份、退役核对版号、不可还原标记及关联历史。
func (p *purgeTxn) erase(ctx context.Context) error {
	if err := p.clearArchive(ctx); err != nil {
		return err
	}
	b := p.change().ClearCipher().ClearObjectKey().SetPurgedAt(p.now).SetEraseState("PURGED")
	return p.save(ctx, b, PurgeEvent{Stage: "PURGED"})
}
