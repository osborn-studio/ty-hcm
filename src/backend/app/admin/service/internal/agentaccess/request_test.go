package agentaccess

import (
	"testing"
)

// TestRequestID 编号随请求传递，没有放过编号时是空的。
func TestRequestID(t *testing.T) {
	if got := RequestID(t.Context()); got != "" {
		t.Fatalf("没有编号时应为空：%s", got)
	}
	if got := RequestID(WithRequestID(t.Context(), "req-1")); got != "req-1" {
		t.Fatalf("编号不对：%s", got)
	}
}
