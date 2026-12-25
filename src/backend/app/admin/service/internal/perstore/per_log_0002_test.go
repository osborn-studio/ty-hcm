// 待核业务跟踪号只回给有权调用者，不能充当运行日志跟踪号。
package perstore

import (
	"bytes"
	"log"
	"testing"
)

// TestPER0002PendingTrace 确认保留业务回查依据且仓储不另行输出业务标识。
func TestPER0002PendingTrace(t *testing.T) {
	const marker = "synthetic-pending-identity"
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	// 安全日志由统一的请求或后台边界负责，仓储不能另写原文。
	got := pending(marker)
	if got.GetOutcome() != "PENDING" || got.GetTraceId() != marker {
		t.Fatal("待核结果或回查依据丢失")
	}
	if buf.Len() != 0 {
		t.Fatal("待核仓储绕过统一日志出口")
	}
}
