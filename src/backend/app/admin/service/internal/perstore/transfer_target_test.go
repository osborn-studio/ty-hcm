// 调动核准件只接受逐级白名单。
package perstore

import (
	"testing"
)

// TestPERTransferNested 选项不属于键名，拒绝未知字段、空值和大小写别名。
func TestPERTransferNested(t *testing.T) {
	var p TermProof
	if decode([]byte(`{"target":{"store":"4002","object":"b"}}`), &p) != nil || p.Target == nil || p.Target.Store != "4002" {
		t.Fatal("合法接收门店未被识别")
	}
	for _, raw := range []string{`{"target":{"salary":1}}`, `{"target":{"Store":"4002"}}`, `{"target":{"object":null}}`, `{"target,omitempty":{}}`} {
		if decode([]byte(raw), &p) == nil {
			t.Fatal("接收资料越过白名单")
		}
	}
}
