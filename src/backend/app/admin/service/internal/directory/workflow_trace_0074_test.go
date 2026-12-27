// 人事受理不信任请求参数，缺少入口的后台办理仍需独立随机号。
package directory

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/perlog"
)

// TestPER0074WorkflowTrace 复用后台已有的受控号，缺少追踪时两次办理不能共用固定值。
func TestPER0074WorkflowTrace(t *testing.T) {
	ctx, err := perlog.Begin(t.Context(), "APPROVAL")
	if err != nil || workflowTrace(ctx) != perlog.Trace(ctx) {
		t.Fatal("未沿用任务的入口跟踪号")
	}
	first, second := workflowTrace(t.Context()), workflowTrace(t.Context())
	if len(first) < 22 || len(second) < 22 || first == second {
		t.Fatal("缺少入口时未独立生成随机号")
	}
}
