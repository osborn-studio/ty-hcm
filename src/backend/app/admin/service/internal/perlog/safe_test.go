// 白名单记录必须在驱动报错、重试及采集故障时仍只含安全元数据。
package perlog

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// TestPER0002DriverRetry 同一调用内的外调、超时和重试由受控跟踪号串联。
func TestPER0002DriverRetry(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	// 模拟驱动把绑定值混在错误和超时原因里的情况。
	const marker = "synthetic-driver+secret/%09"
	ctx, err := Begin(t.Context(), "APPROVAL")
	if err != nil {
		t.Fatal("受控采集器未接收首行")
	}
	driver := errors.New(marker)
	if Record(ctx, "TIMEOUT", errors.Join(driver, context.DeadlineExceeded)) != nil || Record(ctx, "RETRY", nil) != nil {
		t.Fatal("未记录超时和重试")
	}
	// 故障记录不回显原始异常。
	if Record(ctx, "FAILED", driver) != nil {
		t.Fatal("未记录驱动失败")
	}
	checkSequence(t, buf.String(), marker, Trace(ctx))
}

// checkSequence 检查敏感值多种编码，并逐条核对重试过程。
func checkSequence(t *testing.T, raw, marker, id string) {
	t.Helper()
	for _, s := range []string{marker, url.QueryEscape(marker), base64.StdEncoding.EncodeToString([]byte(marker)), hex.EncodeToString([]byte(marker))} {
		if strings.Contains(raw, s) {
			t.Fatal("驱动标记出现在日志")
		}
	}
	// 每次实际动作一条记录，拒绝空日志及未受控额外行。
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	if len(lines) != 4 || len(id) < 20 {
		t.Fatal("调用记录数或跟踪号无效")
	}
	for k, result := range []string{"START", "TIMEOUT", "RETRY", "FAILED"} {
		var e map[string]any
		if json.Unmarshal([]byte(lines[k]), &e) != nil || e["result"] != result || e["traceId"] != id || e["action"] != "APPROVAL" {
			t.Fatal("调用时序或定位不符")
		}
		checkReason(t, e, result)
	}
}

// checkReason 错误栈只允许文件基名和行号，不含绝对路径、参数及地址。
func checkReason(t *testing.T, e map[string]any, result string) {
	t.Helper()
	if result == "START" || result == "RETRY" {
		if e["level"] != "info" || e["stack"] != nil || e["reason"] != nil {
			t.Fatal("普通记录含异常信息")
		}
		return
	}
	// 直接核对固定类别，驱动类型和消息不应进入原因。
	stack, _ := e["stack"].([]any)
	if e["level"] != "error" || e["reason"] != result || len(stack) == 0 {
		t.Fatal("缺少安全错误位置或类别")
	}
	location := regexp.MustCompile(`^[a-zA-Z0-9_-]+\.go:[1-9][0-9]*$`)
	for _, frame := range stack {
		item, _ := frame.(string)
		if !location.MatchString(item) {
			t.Fatal("错误栈含位置以外的信息")
		}
	}
}

// failedSink 模拟接收方拒绝、短写和崩溃。
type failedSink int

// Write 不保存内容，也不转发给其他输出。
func (s failedSink) Write(p []byte) (int, error) {
	switch s {
	case 0:
		return 0, errors.New("synthetic-collector-private")
	case 1:
		return len(p) - 1, nil
	default:
		panic("synthetic-collector-private")
	}
}

// TestPER0002Collector 采集失败必须显式返回安全错误，不能降级转印。
func TestPER0002Collector(t *testing.T) {
	old := log.Writer()
	defer log.SetOutput(old)
	// 保护测试输出，不能从 panic 暴露采集器的原错误。
	defer func() {
		if recover() != nil {
			t.Fatal("采集异常穿透")
		}
	}()
	for i := range 3 {
		log.SetOutput(failedSink(i))
		_, err := Begin(t.Context(), "IMPORT")
		if err == nil || strings.Contains(err.Error(), "synthetic-") {
			t.Fatal("采集失败未安全上报")
		}
	}
	// 未开始的追踪不得绕过白名单。
	log.SetOutput(io.Discard)
	if Record(t.Context(), "RETRY", nil) == nil {
		t.Fatal("无追踪号仍可采集")
	}
}

// TestPER0002Allowlist 伪造的动作和结果码不能写入采集器。
func TestPER0002Allowlist(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	// 不允许外部自由文本充当动作或字段。
	const marker = "synthetic-secret"
	if _, err := Begin(t.Context(), marker); err == nil || buf.Len() != 0 {
		t.Fatal("未拒绝未登记的动作")
	}
	ctx, err := Begin(t.Context(), "EXPORT")
	if err != nil {
		t.Fatal("未能启动合法任务")
	}
	before := buf.Len()
	if Record(ctx, marker, nil) == nil || buf.Len() != before {
		t.Fatal("未拒绝自由文本结果码")
	}
}

// TestPER0016CaseRecord 只有失败记录可带原单编号，编号必须是有效数字，仍不带异常原文。
func TestPER0016CaseRecord(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	// 没有追踪号或编号无效时拒绝，不写半条记录。
	const marker = "synthetic-delivery-private"
	if RecordCase(t.Context(), "FAILED", 7, nil) == nil || buf.Len() != 0 {
		t.Fatal("无追踪号仍可采集")
	}
	ctx, err := Begin(t.Context(), "APPROVAL")
	if err != nil {
		t.Fatal("受控采集器未接收首行")
	}
	buf.Reset()
	if RecordCase(ctx, "FAILED", 0, nil) == nil || RecordCase(ctx, marker, 7, nil) == nil || buf.Len() != 0 {
		t.Fatal("未拒绝无效编号或自由文本结果")
	}
	if RecordCase(ctx, "FAILED", 7, errors.New(marker)) != nil {
		t.Fatal("未记录失败")
	}
	// 原单编号按数字保存，原因仍取固定类别。
	var e map[string]any
	if json.Unmarshal(buf.Bytes(), &e) != nil || e["case"] != float64(7) || strings.Contains(buf.String(), marker) {
		t.Fatal("原单编号缺失或泄露原文")
	}
	checkReason(t, e, "FAILED")
}
