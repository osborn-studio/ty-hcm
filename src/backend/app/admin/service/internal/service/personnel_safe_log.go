// 人事审批依赖调用只传递受控动作和错误分类，业务回执保持原样。
package service

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/perlog"
)

// personnelDependency 记录一次调用的前后状态，不接收业务参数，不自行重试。
func personnelDependency[T any](ctx context.Context, run func() (*T, error)) (out *T, err error) {
	// HTTP 请求沿用入口上下文，内部调用单独建立安全追踪。
	if perlog.Trace(ctx) == "" {
		ctx, err = perlog.Begin(ctx, "APPROVAL")
	} else {
		err = perlog.Record(ctx, "START", nil)
	}
	if err != nil {
		return nil, err
	}
	// 崩溃原值不得进入通用恢复器，外调成功后也不因采集故障重发。
	defer func() {
		if recover() != nil {
			out, err = nil, errors.New("人事审批调用异常")
			_ = perlog.Record(ctx, "PANIC", nil)
			return
		}
		_ = perlog.Record(ctx, dependencyResult(err), err)
	}()
	return run()
}

// dependencyResult 只允许受控结果，不查看错误原文。
func dependencyResult(err error) string {
	switch {
	case err == nil:
		return "OK"
	case errors.Is(err, context.DeadlineExceeded):
		return "TIMEOUT"
	default:
		return "FAILED"
	}
}
