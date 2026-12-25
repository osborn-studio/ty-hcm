// 清理异常保留中断语义，运维出口必须有安全、完整的一对记录。
package directory

import (
	"bytes"
	"encoding/json"
	"log"
	"strings"
	"testing"
)

// TestPER0002CleanupPanic 清理中断必须留下自己的错误，不能只靠外层动作上报。
func TestPER0002CleanupPanic(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	// 内层异常应当中断原操作，且不得把外部崩溃值带向上游。
	defer func() {
		value, _ := recover().(string)
		if value == "" || strings.Contains(value, "synthetic-") || strings.Contains(buf.String(), "synthetic-") {
			t.Fatal("未安全中断清理")
		}
		// 清理动作自己的错误记录须与开始记录同号。
		d := json.NewDecoder(&buf)
		var a, b map[string]any
		if d.Decode(&a) != nil || d.Decode(&b) != nil || d.More() {
			t.Fatal("清理崩溃缺记录")
		}
		if a["result"] != "START" || b["action"] != "CLEANUP" || b["result"] != "PANIC" || b["reason"] != "PANIC" || b["traceId"] != a["traceId"] {
			t.Fatal("清理崩溃不能独立定位")
		}
	}()
	personnelCleanup(func() error { panic("synthetic-discard-path") })
}
