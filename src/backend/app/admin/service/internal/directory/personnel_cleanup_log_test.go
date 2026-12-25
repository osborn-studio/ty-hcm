// 文件回收失败不能走平台原始堆栈出口。
package directory

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"testing"
)

// TestPER0002CleanupFailure 保留一次清理并以受控记录报告失败。
func TestPER0002CleanupFailure(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	count := 0
	personnelCleanup(func() error { count++; return errors.New("synthetic-file-path") })
	// 不能因为记录失败就跳过清理或自行重试。
	var first, last map[string]any
	d := json.NewDecoder(&buf)
	if count != 1 || strings.Contains(buf.String(), "synthetic-file-path") || d.Decode(&first) != nil || d.Decode(&last) != nil || d.More() {
		t.Fatal("文件清理未安全记录")
	}
	if first["action"] != "CLEANUP" || first["result"] != "START" || last["result"] != "FAILED" || last["level"] != "error" || last["traceId"] != first["traceId"] {
		t.Fatal("清理失败未关联")
	}
}
