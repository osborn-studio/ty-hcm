// 仅修复填写方式显式 false 的既定含义，原文防未知键和错类型边界不变。
package service

import (
	"testing"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
)

// TestPER0071ProxySwitchFalse 切回本人接受显式 false，别名、空值和伪默认不放行。
func TestPER0071ProxySwitchFalse(t *testing.T) {
	q := &api.EntryProxySwitchRequest{Target: &api.EntryVerifyTarget{CaseId: "1", RevisionId: "2", Version: "3", FillEpoch: "4"}, RequestId: "switch-self"}
	base := `{"target":{"caseId":"1","revisionId":"2","version":"3","fillEpoch":"4"},"requestId":"switch-self"`
	for _, suffix := range []string{`}`, `,"proxy":false}`} {
		if !exactDraftBody(q, []byte(base+suffix)) {
			t.Fatal("合法回切本人请求被拒绝")
		}
	}
	// 其他键及类型仍需与实际解析出的消息逐字对应。
	for _, suffix := range []string{`,"proxy":null}`, `,"proxy":0}`, `,"proxy":"false"}`, `,"proxy":true}`, `,"reason":{}}`, `,"proxyBy":"8"}`, `,"proxy":false,"extra":false}`} {
		if exactDraftBody(q, []byte(base+suffix)) {
			t.Fatal("显式 false 放宽了其他原文限制")
		}
	}
}
