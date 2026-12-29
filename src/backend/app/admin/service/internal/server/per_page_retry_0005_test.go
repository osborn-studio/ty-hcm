// 关闭本机识别时不误报已重新识别。
package server_test

import (
	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"testing"
)

// TestPERPage0005Retry 未开放时不下发重试动作，伪造的重试也不能改核验结论。
func TestPERPage0005Retry(t *testing.T) {
	require.True(t, (&api.EntryItemVerifyRequest{RetryRecognition: true}).GetRetryRecognition())
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	e2eFillSelf(t, &e)
	page := e.verification(t, "PENDING")
	require.NotContains(t, page["actions"], "RETRY_RECOGNITION")
	q := itemRequest36(page["target"].(object), "name", 1)
	delete(q, "verified")
	delete(q, "pass")
	q["retryRecognition"] = true
	e.x.reader.call(t, verifyPath+"item/verify", q, 409)
	require.Equal(t, page["target"], e.verification(t, "PENDING")["target"])
}
