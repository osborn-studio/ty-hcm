// 人事查阅和导入失败响应须携带不与敏感字段名冲突的随机号。
package perlog

import (
	"encoding/hex"
	"testing"
)

// TestPER0005TraceAlphabet 保留至少 128 位随机载荷，十六进制字符不能组成薪酬等敏感标记。
func TestPER0005TraceAlphabet(t *testing.T) {
	ctx, err := Begin(t.Context(), "PersonnelImportConfirm")
	if err != nil {
		t.Fatal("导入追踪未建立")
	}
	id := Trace(ctx)
	raw, err := hex.DecodeString(id)
	// 同一字节序列须有唯一小写表示，不截短随机载荷。
	if err != nil || len(raw) < 16 || hex.EncodeToString(raw) != id {
		t.Fatal("随机追踪号须完整编码为至少 128 位的小写十六进制串")
	}
	if err := Record(ctx, "400", nil); err != nil {
		t.Fatal("导入拒绝追踪未收尾")
	}
}
