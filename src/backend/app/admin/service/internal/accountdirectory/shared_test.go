// 只有服务端核准的企业管理上下文允许读取共享账号。
package accountdirectory

import (
	"encoding/json"
	"testing"
)

// TestSharedScopePrivate 共享管理标记不得通过传输 JSON 输入或输出。
func TestSharedScopePrivate(t *testing.T) {
	var scope Scope
	expectError(t, json.Unmarshal([]byte(`{"Shared":true,"shared":true}`), &scope), nil)
	if scope.Shared {
		t.Fatal("传输字段改变了共享管理资格")
	}
	scope.Shared = true
	raw, err := json.Marshal(scope)
	expectError(t, err, nil)
	var roundTrip Scope
	expectError(t, json.Unmarshal(raw, &roundTrip), nil)
	if roundTrip.Shared {
		t.Fatal("共享管理标记进入传输内容")
	}
}
