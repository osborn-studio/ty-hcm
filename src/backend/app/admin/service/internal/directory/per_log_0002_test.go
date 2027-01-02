// 人事后台取不到授权时，导入导出均须留下可关联的安全记录。
package directory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"testing"
	"time"
)

// TestPER0002JobRefusal 以无授权主体触发真实领取拒绝，不建库或读取文件。
func TestPER0002JobRefusal(t *testing.T) {
	const key = "synthetic-job-secret+%2F"
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	// 导出与导入分别走原后台函数，任务号不能用作跟踪号。
	(&exportRun{request: key}).background(SelfAccess{}, key)
	first := checkJobLog(t, buf.String(), "EXPORT")
	buf.Reset()
	(&importRun{request: key, id: key}).background(SelfAccess{}, key)
	// 两次调用不能复用跟踪号。
	if first == checkJobLog(t, buf.String(), "IMPORT") {
		t.Fatal("两个不同任务复用了跟踪号")
	}
}

// checkJobLog 拒绝路径必须成对出现，不能用空日志通过保密检查。
func checkJobLog(t *testing.T, raw, action string) string {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	// 不允许把请求号和内部类型直接写到其他行。
	if len(lines) != 2 || strings.Contains(raw, "synthetic-job") {
		t.Fatal("后台任务未按白名单成对记录")
	}
	first := jobRecord(t, lines[0], action)
	last := jobRecord(t, lines[1], action)
	// 检查拒绝与开始的关联，禁止将领取失败登记为完成。
	if first["result"] != "START" || first["level"] != "info" || first["traceId"] != last["traceId"] {
		t.Fatal("后台首行或跟踪号不正确")
	}
	stack, _ := last["stack"].([]any)
	if last["level"] != "error" || last["result"] != "REFUSED" || last["reason"] != "REFUSED" || len(stack) == 0 {
		t.Fatal("后台拒绝缺少错误分类和安全栈")
	}
	return first["traceId"].(string)
}

// jobRecord 核验字段和值，仅报告固定错误，避免失败时二次泄漏。
func jobRecord(t *testing.T, raw, action string) map[string]any {
	t.Helper()
	var event map[string]any
	if json.Unmarshal([]byte(raw), &event) != nil || event["action"] != action {
		t.Fatal("后台动作不是受控 JSON")
	}
	// 检查随机号、时间与约定字段。
	trace, _ := event["traceId"].(string)
	stamp, _ := event["time"].(string)
	if _, err := time.Parse(time.RFC3339Nano, stamp); err != nil || len(trace) < 20 {
		t.Fatal("后台定位信息无效")
	}
	for k := range event {
		switch k {
		case "action", "traceId", "time", "level", "result", "reason", "stack", "fields":
		default:
			t.Fatal("后台日志多出未授权字段")
		}
	}
	return event
}

// TestPER0016DeliveryOutcome 复核没通过、超时和其他故障要分得开，才知道该找人处理还是查服务。
func TestPER0016DeliveryOutcome(t *testing.T) {
	for want, err := range map[string]error{
		"REFUSED": fmt.Errorf("synthetic: %w", ErrConflict),
		"TIMEOUT": context.DeadlineExceeded,
		"FAILED":  errors.New("synthetic-driver"),
	} {
		if got := deliveryOutcome(err); got != want {
			t.Fatal("投递结果分类不符", want, got)
		}
	}
	// 越权同样属于复核没通过。
	if deliveryOutcome(ErrForbidden) != "REFUSED" {
		t.Fatal("越权未归为拒绝")
	}
}
