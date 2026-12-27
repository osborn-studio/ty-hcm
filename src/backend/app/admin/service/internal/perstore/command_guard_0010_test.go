// 只用合成请求检查命令回读、拒绝和回滚重试，覆盖每种处置能否携带原引用。
package perstore

import (
	"errors"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/flow"
)

// guardCase 保存原尝试与本次请求的独立副本，子项之间不共享改动。
type guardCase struct {
	commandAttempt              // 已有命令或原事务尝试的可信依据。
	current        flow.Request // 本次由服务端重新构造的请求。
}

// TestPER0010CommandGuard 在相同的原受理上逐项改变重试条件。
func TestPER0010CommandGuard(t *testing.T) {
	// 摘要只使用合成值，原请求与现请求各持一份。
	q := flow.Request{TenantID: 2, BookID: 4, ActorKey: "u:3:b:7:agent:9", ActionCode: "PER_DRAFT_SAVE",
		RequestKey: "request-1", ObjectKey: "revision:8", Digest: digest([]byte("sample-version-1"))}
	c := guardCase{commandAttempt: commandAttempt{original: q, readable: true, primaryRef: "revision:8"}, current: q}
	// 有权且已核清才允许持原引用回读。
	c.check(t, "同键同义回原引用", commandReplay, nil)
	c.conflicts(t)
	c.forbidden(t)
	c.invalidRequests(t)
	// 未决提交、主库查空与明确回滚分开验证。
	c.unresolved(t)
	c.retryBounds(t)
	c.noRetry(t)
}

// check 比较处置、业务错误和引用，拒绝或回查时不准泄露原受理。
func (c guardCase) check(t *testing.T, name string, want commandAction, wantErr error) {
	t.Helper()
	// 每种处置都必须验证引用，避免仅错误正确却返回敏感结果。
	t.Run(name, func(t *testing.T) {
		got, ref, err := c.decide(c.current)
		wantRef := ""
		// 只有无误重放能拿到原主库引用。
		if want == commandReplay {
			wantRef = c.primaryRef
		}
		// 只输出处置、错误分类及引用匹配情况。
		if got != want || !errors.Is(err, wantErr) || ref != wantRef {
			t.Fatalf("处置=%d 期望=%d 错误=%v 期望=%v 引用匹配=%t", got, want, err, wantErr, ref == wantRef)
		}
	})
}

// conflicts 改变受理语义或请求域，禁止把旧结果当作新命令的结果。
func (c guardCase) conflicts(t *testing.T) {
	// 原对象和原摘要必须同时匹配。
	c.current.ObjectKey = "revision:9"
	c.check(t, "换对象", commandStop, flow.ErrConflict)
	c.current = c.original
	c.current.Digest = digest([]byte("sample-version-2"))
	c.check(t, "同键异义", commandStop, flow.ErrConflict)
	// 失权时禁止借冲突响应探测原请求是否一致。
	c.readable = false
	c.check(t, "失权且异义", commandStop, flow.ErrForbidden)
	// 换动作或换键不得复用原请求。
	c.readable, c.current = true, c.original
	c.current.ActionCode = "PER_DRAFT_VOID"
	c.check(t, "换动作", commandStop, flow.ErrConflict)
	c.current = c.original
	c.current.RequestKey = "request-2"
	c.check(t, "换键不沿用", commandStop, flow.ErrConflict)
}

// forbidden 检查权限、企业、账套和主体，不因有无回执改变拒绝结果。
func (c guardCase) forbidden(t *testing.T) {
	// 即使标记可读也不能跨主体、企业或账套。
	c.current.ActorKey = "u:3:b:8:agent:9"
	c.check(t, "换绑", commandStop, flow.ErrForbidden)
	c.current = c.original
	c.current.TenantID++
	c.check(t, "跨企业", commandStop, flow.ErrForbidden)
	c.current = c.original
	c.current.BookID++
	c.check(t, "跨账套", commandStop, flow.ErrForbidden)
	// 无权时不得区分命中、未命中和在途。
	c.readable, c.current = false, c.original
	c.check(t, "失权命中", commandStop, flow.ErrForbidden)
	c.primaryRef = ""
	c.check(t, "失权查空", commandStop, flow.ErrForbidden)
	c.commitUnknown = true
	c.check(t, "失权且失联", commandStop, flow.ErrForbidden)
}

// invalidRequests 按人事命令域和工作流原有校验规则检查边界。
func (c guardCase) invalidRequests(t *testing.T) {
	// 两端都是合法的非空格可见字符。
	for _, key := range []string{"!", strings.Repeat("~", 128)} {
		// 保持两份依据一致，单独检验长度界限。
		c.current.RequestKey, c.original.RequestKey = key, key
		c.check(t, "合法请求号", commandReplay, nil)
	}
	// 无效输入即使和原值完全一致也不得通过。
	for _, key := range []string{"", "a b", "\x1f", "\x7f", "单", strings.Repeat("x", 129)} {
		// 覆盖空串、空格、控制符、非 ASCII 与超长输入。
		c.current.RequestKey, c.original.RequestKey = key, key
		c.check(t, "拒绝无效请求号", commandStop, flow.ErrInvalid)
	}
	// 回到合法请求号后检查动作和摘要。
	c.current.RequestKey, c.original.RequestKey = "!", "!"
	c.invalidBasis(t)
}

// invalidBasis 只接受服务端人事动作和完整摘要。
func (c guardCase) invalidBasis(t *testing.T) {
	// 前缀必须逐字匹配，且必须有具体动作。
	for _, action := range []string{"PERX_SAVE", "per_SAVE", "PER_"} {
		// 防止其他动作域落入人事索引。
		c.current.ActionCode, c.original.ActionCode = action, action
		c.check(t, "非法动作域", commandStop, flow.ErrInvalid)
	}
	// 不能拿坏摘要同值比较通过。
	c.current.ActionCode, c.original.ActionCode = "PER_DRAFT_SAVE", "PER_DRAFT_SAVE"
	c.original.Digest = "broken"
	c.check(t, "原摘要损坏", commandStop, flow.ErrInvalid)
}

// unresolved 主库未核清、回执冲突或失联时禁止返回结果或转写。
func (c guardCase) unresolved(t *testing.T) {
	// 超时前看到的结果引用不能证明已提交。
	c.commitUnknown = true
	c.check(t, "失联即使有引用", commandReadPrimary, nil)
	c.primaryRef = ""
	c.check(t, "失联查空", commandReadPrimary, nil)
	// 失联优先于相互矛盾的回滚信号。
	c.sqlState, c.rollbackConfirmed, c.retryLimit = "40P01", true, 2
	c.check(t, "未知压过回滚信号", commandReadPrimary, nil)
	// 没有明确回滚依据，不能从空回执推断失败。
	c.commitUnknown, c.rollbackConfirmed, c.sqlState = false, false, ""
	c.check(t, "仅查空", commandReadPrimary, nil)
	c.primaryRef = " "
	c.check(t, "原引用无效", commandReadPrimary, nil)
}

// retryBounds 只有明确回滚的死锁和序列化失败才允许预算内按原键重试。
func (c guardCase) retryBounds(t *testing.T) {
	c.primaryRef, c.retryLimit = "", 2
	// 每种允许重试的原因都检查回滚证据和次数边界。
	for _, state := range []string{"40P01", "40001"} {
		// 未确认回滚只回查，确认后才准第一次和最后一次重试。
		c.sqlState, c.rollbackConfirmed, c.retries = state, false, 0
		c.check(t, state+"未确认回滚", commandReadPrimary, nil)
		c.rollbackConfirmed = true
		c.check(t, state+"首次重试", commandRetry, nil)
		c.retries = 1
		c.check(t, state+"最后一次", commandRetry, nil)
		// 到达或超过预算都不能继续投递。
		c.retries = 2
		c.check(t, state+"耗尽", commandStop, flow.ErrState)
		c.retries = 3
		c.check(t, state+"已超限", commandStop, flow.ErrState)
	}
}

// noRetry 唯一冲突重读，普通错误和失权均不能用回滚绕过。
func (c guardCase) noRetry(t *testing.T) {
	// 结果与回滚证据矛盾，必须回查。
	c.rollbackConfirmed, c.sqlState, c.retryLimit = true, "40P01", 1
	c.check(t, "回滚却有回执", commandReadPrimary, nil)
	c.primaryRef, c.retryLimit = "", 0
	c.check(t, "未给预算", commandStop, flow.ErrState)
	// 同键同权仍是重试前提。
	c.retryLimit, c.readable = 1, false
	c.check(t, "重试前失权", commandStop, flow.ErrForbidden)
	c.readable, c.current.RequestKey = true, "request-2"
	c.check(t, "换键不能重试", commandStop, flow.ErrConflict)
	// 非瞬态错误和唯一冲突走不同路径。
	c.current, c.sqlState = c.original, "23505"
	c.check(t, "唯一冲突重读", commandReadPrimary, nil)
	c.sqlState = "23503"
	c.check(t, "非重试错误", commandStop, flow.ErrState)
}
