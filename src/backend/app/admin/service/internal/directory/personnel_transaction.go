// 人事名册和原单在同一套主库事务内重核当前选账、账号和绑定，再处理受理回执。
package directory

import (
	"context"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// personnelMode 区分单次普通写入及有命令凭据可查的事务。
type personnelMode uint8

const (
	personnelReadOnly personnelMode = iota // 共享锁读取。
	personnelWrite                         // 一般写入，外部交接不由此层重试。
	personnelCommand                       // 先复核请求再办理，结果未知只能回查。
)

// personnelWork 只返回已成功提交或主库复核出的结果。
func personnelWork[T any](ctx context.Context, s SelfAccess, mode personnelMode, fn func(*workSession) (*T, error)) (*T, error) {
	work := commandWork{op: roles.AccountOperation{Write: mode != personnelReadOnly}}
	if mode == personnelCommand {
		work.cmd = &perstore.Command{}
	}
	actor := s.personnelActor()
	var out *T
	// 重试和回查均重建授权会话，不携带未提交的局部结果。
	work.op.Run = func(c context.Context, tx *ent.Tx, v roles.AccountSnapshot) error {
		w := &workSession{ctx: c, subject: s.User, command: work.cmd, Editor: roles.Editor{Tx: tx, Actor: actor, AccountSnapshot: v}}
		var err error
		out, err = fn(w)
		return err
	}
	if err := work.execute(ctx, s, actor); err != nil {
		return nil, err
	}
	return out, nil
}

// commandWork 业务回调和本次请求唯一的回读状态。
type commandWork struct {
	op      roles.AccountOperation // 锁内业务回调。
	cmd     *perstore.Command      // 本次请求的主库回查状态。
	preview bool                   // 只看结果、不留下命令的预览，可以从头再来。
}

// execute 未登记原命令的流程不允许自动重做。
func (w commandWork) execute(ctx context.Context, s SelfAccess, a roles.Actor) error {
	if !s.User.ContextCurrent() || a.MembershipID == 0 || !a.SelectionEnabled {
		return roles.ErrForbidden
	}
	// 只有明确传入命令保护的写入可以有限重试。
	if w.cmd != nil {
		return w.cmd.Run(ctx, s.Store, a, w.op)
	}
	if w.preview {
		return w.repeat(ctx, s.Store, a)
	}
	return s.Store.WithWork(ctx, a, w.op)
}

// repeat 预览等锁时，办理依据可能刚被别人改变。整笔回滚后按最新状态重新取一次，次数与确认相同，仍不稳定就按状态已变化回答。
func (w commandWork) repeat(ctx context.Context, store *roles.Store, a roles.Actor) error {
	for retry := 0; ; retry++ {
		got := store.TryLocked(ctx, a, w.op)
		if !got.Retryable() {
			return got.BusinessError()
		}
		if retry >= roles.RetryLimit {
			return roles.ErrConflict
		}
	}
}

// personnelActor 仅将登录会话中的可信字段传递给平台事务。
func (s SelfAccess) personnelActor() roles.Actor {
	a := s.User
	return roles.Actor{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, BookID: a.BookID, Choice: a.Choice, SelectionEnabled: a.SelectionEnabled}
}

// personnelActor 绑定代次由当前主库提供，相同账号换绑不能使用旧受理。
func (x *workSession) personnelActor(binding int64) string {
	return fmt.Sprintf("u:%d:m:%d:b:%d", x.Actor.UserID, x.Actor.MembershipID, binding)
}

// checkPersonnelLock 区分存储失败与实际依赖已变化，后者必须重新取锁。
func checkPersonnelLock(matched bool, err error) error {
	if err == nil && !matched {
		return roles.ErrWorkSetChanged
	}
	return err
}
