// 人事导出限流对外统一按频率限制返回，并通过 Retry-After 头告知建议等待的秒数。
package service

import (
	"context"
	"math"
	"strconv"
	"time"

	// 应答头只能经当前请求的传输对象写入。
	"github.com/go-kratos/kratos/v2/transport"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
)

// payrollCall 复用名册入口，并把预览额度用尽映射为统一的频率限制；命中时带回剩余等待时长。
func payrollCall(ctx context.Context, s *Platform, in *api.PersonnelPayrollQuery) (*api.PersonnelPayrollReply, time.Duration, error) {
	var wait time.Duration
	out, err := rosterCall(ctx, s, in, func(a directory.SelfAccess) (*api.PersonnelPayrollReply, error) {
		reply, err := a.PayrollPreview(ctx, in)
		// 预览额度用尽与文件限流一样映射为统一的频率限制，其余错误原样交回。
		if remain, limited := directory.ExportWait(err); limited {
			wait, err = remain, errPERBusy
		}
		return reply, err
	})
	return out, wait, err
}

// exportRetrySeconds 把剩余等待时长换算为重试秒数：向上取整，并限定在 1 秒到滚动窗口长度之间。
func exportRetrySeconds(wait time.Duration) int {
	return max(1, min(int(directory.ExportWindow.Seconds()), int(math.Ceil(wait.Seconds()))))
}

// personnelRetryAfter 为限流响应写入 Retry-After 头，供工资预览和后续文件限流共用。
// wait 是目录层给出的剩余等待时长；须在返回 429 之前调用，非 HTTP 调用没有应答头，直接跳过。
func personnelRetryAfter(ctx context.Context, wait time.Duration) {
	tr, ok := transport.FromServerContext(ctx)
	if !ok {
		return
	}
	tr.ReplyHeader().Set("Retry-After", strconv.Itoa(exportRetrySeconds(wait)))
}
