// 审批调用只向上层返回原业务结果，不把依赖错误、请求正文或崩溃值复制到日志。
package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"testing"
)

// TestPER0002ApprovalDependency 验证超时后由调用方重试，不能暗中多发审批。
func TestPER0002ApprovalDependency(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	// 第一次超时仍须保留错误链。
	calls := 0
	run := timeoutOnce(&calls)
	if got, err := personnelDependency(t.Context(), run); got != nil || !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
		t.Fatal("外调超时未隔离")
	}
	verifyDependency(t, buf.String(), "TIMEOUT")
	buf.Reset()
	// 仅调用方明确重试后才执行第二次。
	if got, err := personnelDependency(t.Context(), run); err != nil || got != &calls || calls != 2 {
		t.Fatal("重试结果错误")
	}
	verifyDependency(t, buf.String(), "OK")
}

// TestPER0002ApprovalPanic 不回传外调原值，调用方仍能识别异常。
func TestPER0002ApprovalPanic(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	// 测试日志也不回显崩溃原值。
	defer func() {
		if recover() != nil {
			t.Fatal("外调异常穿透")
		}
	}()
	result, err := personnelDependency(t.Context(), func() (*int, error) { panic("synthetic-secret") })
	if result != nil || err == nil || strings.Contains(err.Error(), "synthetic-secret") {
		t.Fatal("外调异常未隔离")
	}
	verifyDependency(t, buf.String(), "PANIC")
}

// verifyDependency 调用前后使用同一个随机号和白名单动作。
func verifyDependency(t *testing.T, raw, result string) {
	t.Helper()
	var a, b map[string]any
	d := json.NewDecoder(strings.NewReader(raw))
	if strings.Contains(raw, "synthetic-secret") || d.Decode(&a) != nil || d.Decode(&b) != nil || d.More() {
		t.Fatal("外调未产生安全日志对")
	}
	// 对照真实的状态变化，避免把异常记为成功。
	id, _ := a["traceId"].(string)
	if len(id) < 20 || b["traceId"] != id || a["action"] != "APPROVAL" || b["action"] != a["action"] {
		t.Fatal("外调追踪不连续")
	}
	if a["result"] != "START" || b["result"] != result {
		t.Fatal("外调结果不符")
	}
}

// timeoutOnce 第一次返回模拟超时，第二次返回原计数的指针。
func timeoutOnce(calls *int) func() (*int, error) {
	return func() (*int, error) {
		(*calls)++
		if *calls == 1 {
			return nil, errors.Join(context.DeadlineExceeded, errors.New("synthetic-secret"))
		}
		return calls, nil
	}
}
