// 登记开户、发单、批次关联和原件副本必须由同一次提交确认。
package service

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// HireDestination 从真实发单回执确定留存用途、期限和本组临时使用撤销动作。
type HireDestination func(context.Context, *ent.Tx, perstore.ImportReceipt) (data.Adoption, error)

// HireFiling 所有依赖由锁内业务服务提供，不能接受客户端的账号、归属或资料引用。
type HireFiling struct {
	Check   directory.ImportRecheck            // 确认前的批量复核
	Resolve func(HireKey) (HireBinding, error) // 实际账号依赖和发单器
	Use     HireDestination                    // 受理后只允许归到本单
}

// hireOriginal 整批预检不保留事务，逐人确认要重读原件。
type hireOriginal struct {
	book HireWorkbook    // 原上传范围及凭据
	use  HireDestination // 受控资料归属
}

// attempt 每次重试重建开户计划、取锁集合和原件会话。
func (p LockedHires) attempt(ctx context.Context, k HireKey, run func(HireIssuer) error) (roles.WorkAttempt, error) {
	if p.original == nil {
		op, err := p.prepare(k, run)
		if err != nil {
			return roles.WorkAttempt{}, err
		}
		return p.Store.TryWork(ctx, p.Actor, op), nil
	}
	// 原件受理不另启第二个事务，保留 TryWork 的未明提交标记。
	f := &filedIssuer{use: p.original.use}
	op, err := p.prepare(k, func(i HireIssuer) error {
		if i == nil {
			return roles.ErrConflict
		}
		f.HireIssuer = i
		return run(f)
	})
	if err != nil {
		return roles.WorkAttempt{}, err
	}
	return p.original.book.issue(ctx, op, f), nil
}

// issue 只在受控回调中提供当前受理事务，退出后立即释放引用。
func (b HireWorkbook) issue(ctx context.Context, op roles.AccountOperation, f *filedIssuer) roles.WorkAttempt {
	run := op.Run
	op.Run = nil
	q := data.ImportOperation{Accounts: op}
	q.Run = func(c context.Context, tx *ent.Tx, s roles.AccountSnapshot, src *data.ImportSource) error {
		f.session = directory.ImportSession{Intake: b.Intake, Source: src, Tx: tx}
		defer func() { f.session = directory.ImportSession{} }()
		return run(c, tx, s)
	}
	return b.Repo.TryImport(ctx, b.Intake.Upload, q)
}

// filedIssuer 原单只读回查不会触发发单或再次归单。
type filedIssuer struct {
	HireIssuer                         // 第四批同事务发单接点
	use        HireDestination         // 核准的留存用途
	session    directory.ImportSession // 加锁原件
	attempt    perstore.ImportAttempt  // 当前登记尝试
}

// Current 沿用上游锁内核对的登记尝试，不接受预检时的旧回执。
func (f *filedIssuer) Current(ctx context.Context) (HireLock, error) {
	l, err := f.HireIssuer.Current(ctx)
	if err == nil {
		f.attempt = l.Attempt
	}
	return l, err
}

// Issue 只有原申请、真实子命令和待填写草稿完全一致才能挂接个人副本。
func (f *filedIssuer) Issue(ctx context.Context, q HireOrder) (perstore.ImportReceipt, error) {
	r, err := f.HireIssuer.Issue(ctx, q)
	if err != nil {
		return perstore.ImportReceipt{}, err
	}
	if r.State != "ACCEPTED" || f.attempt.Match(r) != nil || f.use == nil {
		return perstore.ImportReceipt{}, roles.ErrConflict
	}
	a, err := f.use(ctx, f.session.Tx, r)
	if err != nil {
		return perstore.ImportReceipt{}, err
	}
	// 挂接失败向外返回错误，由统一事务回滚开户和发单。
	_, err = f.session.Adopt(ctx, directory.ImportCopy{Attempt: f.attempt, Receipt: r, Adoption: a})
	if err != nil {
		return perstore.ImportReceipt{}, err
	}
	return r, nil
}
