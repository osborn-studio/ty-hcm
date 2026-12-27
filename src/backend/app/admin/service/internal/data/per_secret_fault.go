// 密文操作只记录允许的类别，不向日志传递依赖错误或任何材料。
package data

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perlog"
)

// errSecretFault 仅用于内部分类，统一在仓储边界收回。
var errSecretFault = errors.New("资料依赖不可用")

// secretFailure 用固定结果码区分访问拒绝、超时和系统故障，保持原有对外错误。
func secretFailure(ctx context.Context, err error) error {
	code := "FAILED"
	var blocked *RetirementBlocked
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded):
		code = "TIMEOUT"
	case errors.Is(err, errSecret) || ent.IsNotFound(err) || errors.As(err, &blocked):
		code = "REFUSED"
	}
	// 不向采集器交出原始错误；仅维护调用者可查看阻塞数量。
	if perlog.Record(ctx, code, errSecret) == nil && blocked != nil {
		return blocked
	}
	return errSecret
}

// secretDenied 可信授权方只以拒绝或超时影响日志，不记录原因文本。
func secretDenied(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	return errSecret
}
