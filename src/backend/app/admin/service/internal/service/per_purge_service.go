// 清除任务只处理库内核准的版本。会话锁从最终核对持续到外删与回执结束。
package service

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// PurgeStore 已提交的投递才能交给物理删除者，结果失联只允许查询。
type PurgeStore interface {
	Prepare(context.Context, per.PurgeKey) (per.PurgeOrder, error)
	BeforeSend(context.Context, per.PurgeOrder) error
	Confirm(context.Context, per.PurgeOrder, per.PurgeResult) error
}

// PurgeStorage 删除和查询是两种不同的动作。
type PurgeStorage interface {
	Erase(context.Context, per.PurgeOrder) (per.PurgeResult, error)
	Probe(context.Context, per.PurgeOrder) (per.PurgeResult, error)
}

// PurgeService 调用方须提供与争议、更正、复制、授权、恢复同序的企业及对象锁。
type PurgeService struct {
	Store    PurgeStore                                                             // 受控事务
	Objects  PurgeStorage                                                           // 私有存储
	WithLock func(context.Context, per.PurgeKey, func(context.Context) error) error // 同一会话覆盖整个回调
}

// errPurge 固定安全错误，调度方据此保持隔离并告警。
var errPurge = errors.New("资料清除待核对")

// ErrPurgeStorage 表示“删除中”件缺少已配置的删除/查证器，必须报警而非静默跳过。
var ErrPurgeStorage = errors.New("资料删除器或对象互斥未配置，待核对")

// Run 同一投递版最多发送一次，只有明确封止的请求才可回封重判。
func (s PurgeService) Run(ctx context.Context, k per.PurgeKey) error {
	ctx, err := perlog.Begin(ctx, "PERSONNEL")
	if err != nil {
		return errPurge
	}
	if err = s.run(ctx, k); err != nil {
		return s.failure(ctx, err)
	}
	if perlog.Record(ctx, "OK", nil) != nil {
		return errPurge
	}
	return nil
}

// failure 保留待处理和缺少删除器的稳定错误，其余统一为安全清除失败。
func (s PurgeService) failure(ctx context.Context, err error) error {
	if errors.Is(err, data.ErrPurgePending) || errors.Is(err, ErrPurgeStorage) {
		_ = perlog.Record(ctx, "FAILED", err)
		return err
	}
	return purgeFailure(ctx, err)
}

// purgeFailure 禁止泄露路径、载体定位和原始错误。
func purgeFailure(ctx context.Context, err error) error {
	code := "FAILED"
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		code = "TIMEOUT"
	}
	if perlog.Record(ctx, code, errPurge) != nil {
		return errPurge
	}
	return errPurge
}

// run 没有进入锁回调或回调失败均不报告完成。
func (s PurgeService) run(ctx context.Context, k per.PurgeKey) error {
	if s.WithLock == nil || s.Store == nil || k.Tenant <= 0 || k.ID <= 0 || k.UID == "" || k.Item == "" || k.Epoch <= 0 {
		return errPurge
	}
	result := errPurge
	// 整个准备、发送与回执阶段都由同一会话锁覆盖。
	err := s.WithLock(ctx, k, func(held context.Context) error {
		order, e := s.Store.Prepare(held, k)
		if e != nil || order.Key != k {
			if errors.Is(e, data.ErrPurgePending) {
				return e
			}
			return errPurge
		}
		if order.Action == per.PurgeDone {
			result = nil
			return nil
		}
		// 回调结束前完成查证和登记，结果与错误一并回传。
		result = s.execute(held, order) // 同锁内完成查证与回执
		// 回调返回后不再持有新授权，调用方仅读取本次结果。
		return result // 仅交回本次结果
	})
	return errors.Join(err, result)
}

// execute 结果未知、返回值与故障矛盾时均保留已登记意图。
func (s PurgeService) execute(ctx context.Context, o per.PurgeOrder) error {
	result, err := s.apply(ctx, o)
	if errors.Is(err, ErrPurgeStorage) {
		return err
	}
	if err != nil || result == per.PurgeUnknown {
		return errors.Join(err, errPurge)
	}
	if s.Store.Confirm(ctx, o, result) != nil || result != per.PurgeAbsent {
		return errPurge
	}
	return nil
}

// apply 此调用尚未发出且明确中止时才回封。查证路径永不重新调用删除。
func (s PurgeService) apply(ctx context.Context, o per.PurgeOrder) (per.PurgeResult, error) {
	switch o.Action {
	case per.PurgeCheck:
		if s.Objects == nil {
			return per.PurgeUnknown, ErrPurgeStorage
		}
		return s.Objects.Probe(ctx, o)
	case per.PurgeSend:
		if s.Objects == nil || s.Store.BeforeSend(ctx, o) != nil || ctx.Err() != nil {
			return per.PurgeRefused, nil
		}
		return s.Objects.Erase(ctx, o)
	}
	return per.PurgeUnknown, errPurge
}
