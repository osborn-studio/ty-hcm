// 复用主库账号及企业锁。只有确认已回滚的同一命令能重新执行业务。
package perstore

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Command 在一次服务请求中固定首次验权后的命令域，不能跨请求共享。
type Command struct {
	original flow.Request // 首次规范化的主体、账套、操作和业务摘要。
	lookup   bool         // 未知提交及唯一冲突仅允许主库回读。
}

// Run 在每次完整重取时重新运行锁内授权，调用方仅提交可回查的写命令。
func (c *Command) Run(ctx context.Context, store *roles.Store, a roles.Actor, op roles.AccountOperation) error {
	// 每次重试均从账号和企业锁开始，最多再试两次。
	for retry := uint8(0); ; retry++ {
		outcome := store.TryWork(ctx, a, op)
		if outcome.Err == nil {
			return nil
		}
		// 未知提交不能把上一事务的响应交给调用方。
		switch c.after(outcome, retry) {
		case commandRetry:
			continue
		case commandReadPrimary:
			c.lookup, op.Write = true, false
			return store.WithWork(ctx, a, op)
		default:
			if outcome.Retryable() {
				return roles.ErrConflict
			}
			return outcome.Err
		}
	}
}

// after 区分尚未形成受理键的取锁失败和已复核请求，业务错误保留原分类。
func (c *Command) after(result roles.WorkAttempt, retries uint8) commandAction {
	a := commandAttempt{original: c.original, readable: true, retries: retries, retryLimit: roles.RetryLimit,
		commitUnknown: result.CommitUnknown, rollbackConfirmed: result.RolledBack}
	a.sqlState = sqlFailure(result.Err)
	// 锁集合已过期时还没有业务命令，必须整笔回滚并在相同限额内重新取键。
	if result.RolledBack && !result.CommitUnknown && errors.Is(result.Err, roles.ErrWorkSetChanged) && retries < a.retryLimit {
		return commandRetry
	}
	// 普通失败或回滚结果不明不能触发另一笔写入。
	if !a.commitUnknown && (!a.rollbackConfirmed || a.sqlState == "") {
		return commandStop
	}
	// 初次 Prior 之前还没有可比较的请求。只有已证实回滚才可按同一限额从头核权。
	if a.original == (flow.Request{}) && a.retryableRollback() {
		return commandRetry
	}
	action, _, err := a.decide(c.original)
	if err != nil {
		return commandStop
	}
	return action
}

// Prior 在当前操作已重新核权后检查主库回执，查空只在首次或已回滚时允许继续。
func (c *Command) Prior(q flow.Request, saved *ent.HcmCommand) error {
	if c.original.RequestKey == "" {
		c.original = q
	}
	// 重取时重新构造的绑定、对象及摘要必须与首次尝试相符。
	if err := flow.Replay(c.original, q, true); err != nil {
		return err
	}
	if saved == nil {
		if c.lookup {
			return flow.ErrState
		}
		return nil
	}
	return checkReceipt(q, saved)
}

// sqlFailure 仅使用驱动实际提供的状态码，禁止匹配错误文本。
func sqlFailure(err error) string {
	var failure interface{ SQLState() string }
	if errors.As(err, &failure) {
		return failure.SQLState()
	}
	return ""
}

// checkReceipt 主体和账套由主库查询条件约束，只使用已提交的原回执。
func checkReceipt(q flow.Request, saved *ent.HcmCommand) error {
	original := q
	original.Digest, original.ObjectKey = saved.RequestDigest, saved.ObjectKey
	attempt := commandAttempt{original: original, readable: true, primaryRef: saved.ResultRef}
	action, _, err := attempt.decide(q)
	if err != nil {
		return err
	}
	if action != commandReplay {
		return flow.ErrState
	}
	return nil
}

// LookupOnly 指示本次调用只可核权并查原回执，不能再试业务写入。
func (c *Command) LookupOnly() bool { return c.lookup }
