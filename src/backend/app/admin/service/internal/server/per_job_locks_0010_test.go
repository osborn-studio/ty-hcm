// 后台服务只能引用已登记的人事任务取锁。使用真实合并确认与独立任务事务验证两种顺序。
package server_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v2/transport"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0010JobBoundary 后台锁不接受请求链、登录身份、空任务、另一企业的任务或虚构编号。
func TestPER0010JobBoundary(t *testing.T) {
	a := approvalSetup(t)
	executionReady(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	task := db.HcmExecution.Query().OnlyX(ctx)
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer cleanup.Finish(tx.Rollback)
	// 即使请求内换成系统视图也不得借后台锁跳过办理身份。
	request := transport.NewServerContext(ctx, struct{ transport.Transporter }{})
	for _, c := range []context.Context{request, t.Context(), viewer.WithMember(ctx, 1, 1)} {
		if _, err = roles.LockPersonnelJob(c, tx, task, nil); !errors.Is(err, roles.ErrForbidden) {
			t.Fatal("人员请求进入服务锁", err)
		}
	}
	checkJobTenant0010(t, ctx, tx, task)
}

// checkJobTenant0010 来源必须能按企业和实际主键从同一数据库重新定位。
func checkJobTenant0010(t *testing.T, ctx context.Context, tx *ent.Tx, task *ent.HcmExecution) {
	t.Helper()
	for _, row := range []*ent.HcmExecution{nil, {}, {ID: task.ID, TenantID: task.TenantID + 1}, {ID: task.ID + 1, TenantID: task.TenantID}} {
		if _, err := roles.LockPersonnelJob(ctx, tx, row, nil); !errors.Is(err, roles.ErrForbidden) {
			t.Fatal("未登记任务取得锁", err)
		}
	}
	version, err := roles.LockPersonnelJob(ctx, tx, task, nil)
	if err != nil || version <= 0 {
		t.Fatal("合法服务任务取锁失败", err)
	}
}

// TestPER0010MergeJobSerial 另一事务写同一人和企业。确认先行时服务看到已合并，服务先行时确认看到完整原件。
func TestPER0010MergeJobSerial(t *testing.T) {
	for _, first := range []bool{true, false} {
		name := "人员先行"
		if first {
			name = "后台先行"
		}
		t.Run(name, func(t *testing.T) { mergeJobRound0010(t, first) })
	}
}

// jobWait0010 区分后台连接的上下文，两个信号仅用于确定相遇顺序。
type jobWait0010 struct {
	db     *ent.Client       // 独立连接池。
	task   *ent.HcmExecution // 已批准的执行依据。
	first  bool              // 后台先锁。
	start  chan struct{}     // 先行方已占有人员。
	arrive chan struct{}     // 后到方申请企业锁。
	a, b   sync.Once         // 每种信号只发送一次。
}

// mergeJobRound0010 先生成真实双人批准，再并发确认和处理同一人员。
func mergeJobRound0010(t *testing.T, first bool) {
	t.Helper()
	a, pair := mergePair(t)
	approved := a.resolveApproval(t, a.resolutionSource(t, "MERGE", pair))
	q := pendingAction(t, a.reader, entryAction(approved, "DISPATCH"))
	ctx, cancel := context.WithTimeout(viewer.NewSystemViewerContext(t.Context()), 20*time.Second)
	defer cancel()
	db := a.db.Client
	task := db.HcmExecution.Query().Where(hcmexecution.HandlerCode("PER_TERM")).OnlyX(ctx)
	w := &jobWait0010{db: db, task: task, first: first, start: make(chan struct{}), arrive: make(chan struct{})}
	w.observe()
	// 双方按数据库行锁排序，不用睡眠预估先后。
	result := make(chan error, 1)
	go func() { result <- w.run(context.WithValue(ctx, w, true)) }()
	if first {
		ensure(t, untilLock0010(ctx, w.start))
	}
	got := a.reader.call(t, approvalPath+"change", q, 200)
	ensure(t, <-result)
	if got["execution"] != "APPLIED" || db.HcmPerPerson.Query().Where(hcmperperson.State("MERGED")).CountX(ctx) != 1 {
		t.Fatal("同一人员合并未完成")
	}
}

// observe 人员先行时实际合并人员才唤起服务。后到方准备请求企业锁后允许先行方完成。
func (w *jobWait0010) observe() {
	w.db.HcmTenantGuard.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			if (ctx.Value(w) == true) != w.first {
				w.b.Do(func() { close(w.arrive) })
			}
			return next.Query(ctx, q)
		})
	}))
	if w.first {
		return
	}
	// 意图登记与落事实分属两笔事务。第二笔实际更新人员时，才让后台进入企业锁。
	w.db.HcmPerPerson.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			w.a.Do(func() { close(w.start) })
			if err := untilLock0010(ctx, w.arrive); err != nil {
				return nil, err
			}
			return next.Mutate(ctx, m)
		})
	})
}

// run 后台只触碰目标本人，结束时由调用方确认提交。
func (w *jobWait0010) run(ctx context.Context) error {
	if !w.first {
		if err := untilLock0010(ctx, w.start); err != nil {
			return err
		}
	}
	result := roles.AttemptTransaction(ctx, w.db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnelJob(ctx, tx, w.task, nil); err != nil {
			return err
		}
		return w.person(ctx, tx)
	})
	return result.Err
}

// person 持锁核实状态，两种先后都通过数据库读到对应的实际归属。
func (w *jobWait0010) person(ctx context.Context, tx *ent.Tx) error {
	p, err := tx.HcmPerPerson.Query().Where(hcmperperson.TenantID(w.task.TenantID), hcmperperson.PersonNo("P0007")).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if w.first {
		if p.State != "ACTIVE" {
			return roles.ErrConflict
		}
		close(w.start)
		return untilLock0010(ctx, w.arrive)
	}
	// 后台连接必须看到确认事务已经提交的人员归属。
	if p.State != "MERGED" {
		return roles.ErrConflict
	}
	return nil
}

// untilLock0010 用明确超时结束未达到同步点的反例。
func untilLock0010(ctx context.Context, ready <-chan struct{}) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-ready:
		return nil
	case <-time.After(15 * time.Second):
		return context.DeadlineExceeded
	}
}
