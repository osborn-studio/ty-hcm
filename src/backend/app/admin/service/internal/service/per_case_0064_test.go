// 入口将文件额度剩余等待时间转换为 429 与整数秒。
package service

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/directory"
)

// TestPER0064Retry 复用现有头部秒数规则，不能丢失非整数秒的等待时间。
func TestPER0064Retry(t *testing.T) {
	e := directory.ExportLimited{Wait: 1100 * time.Millisecond}
	if err := exportError(t.Context(), e); err != errPERBusy || exportRetrySeconds(e.Wait) != 2 {
		t.Fatal("文件入口限流", err)
	}
}
