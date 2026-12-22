package legacycontract

import (
	"testing"
)

// TestCutoverBindingCount 即使新增 RPC 没有 HTTP 注解也须重新评审，两个操作不能共用同一方法和路径。
func TestCutoverBindingCount(t *testing.T) {
	methods := service(t, legacyService).Methods()
	if methods.Len() != len(platformBaseline) {
		t.Fatalf("旧服务 RPC 数量发生变化，实际为 %d", methods.Len())
	}
	seen := map[binding]bool{}
	for n := range methods.Len() {
		m := methods.Get(n)
		routes := httpBindings(m)
		if len(routes) != 1 || seen[routes[0]] {
			t.Fatalf("旧 RPC %s 未唯一对应请求路径", m.Name())
		}
		seen[routes[0]] = true
	}
}
