// 人事后台任务单独计时，以本次随机号记录结果，不使用请求号、文件引用或业务审计号。
package directory

import (
	"context"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/perlog"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// runPersonnelJob 在领取前建立安全出口，排队时间也计入原两分钟期限。
func runPersonnelJob(action string, slots chan struct{}, work func(context.Context) error) {
	ctx, cancel := context.WithTimeout(viewer.NewSystemViewerContext(context.Background()), 2*time.Minute)
	defer cancel()
	// 采集不可用时不领取，任务仍可从原受理回查。
	ctx, err := perlog.Begin(ctx, action)
	if err != nil {
		return
	}
	defer func() {
		if recover() != nil {
			_ = perlog.Record(ctx, "PANIC", nil)
		}
	}()
	// 任务可能超时退出或异常中断，均需释放本地名额。
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
		err = work(ctx)
	case <-ctx.Done():
		err = ctx.Err()
	}
	_ = perlog.Record(ctx, jobOutcome(err), err)
}

// jobOutcome 仅区分可运维状态，不将驱动原文或文件信息写入结果。
func jobOutcome(err error) string {
	switch {
	case err == nil:
		return "OK"
	case errors.Is(err, context.DeadlineExceeded):
		return "TIMEOUT"
	case errors.Is(err, roles.ErrForbidden):
		return "REFUSED"
	default:
		return "FAILED"
	}
}

// personnelCleanup 保留一次文件回收，即使采集故障也不能遗留原件或降级输出。
func personnelCleanup(discard func() error) {
	ctx, logErr := perlog.Begin(context.Background(), "CLEANUP")
	// 保留原来的中断语义，外层只能收到固定标记。
	defer func() {
		if recover() != nil {
			if logErr == nil {
				_ = perlog.Record(ctx, "PANIC", nil)
			}
			panic("人事文件清理异常")
		}
	}()
	err := discard()
	// 原操作结果与清理结果独立，不重复执行业务。
	if logErr == nil {
		_ = perlog.Record(ctx, jobOutcome(err), err)
	}
}
