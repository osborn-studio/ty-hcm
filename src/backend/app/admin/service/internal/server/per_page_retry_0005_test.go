// 关闭本机识别时不误报已重新识别。
package server_test

import (
	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/service"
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

// TestPER56Recognition 人工交件后接上本机合成识别服务，应逐项重试并读回新结论。
func TestPER56Recognition(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	e2eFillSelf(t, &e)
	sock := startSyntheticRecognition22(t, normalReplies22())
	restartRecognition56(t, e.x.reader, service.PaddleOCR(sock.dir, true))
	read := object{"caseId": e.caseID, "purpose": "VERIFY"}
	for _, key := range []string{"name", "bank.number"} {
		page := e.x.reader.call(t, verifyPath+"read", read, 200)
		require.Contains(t, page["actions"], "RETRY_RECOGNITION")
		// 同一代的识别重试不同时提交核验意见。
		item := readingItem36(t, page, key)
		q := itemRequest36(page["target"].(object), key, int32(item["generation"].(float64)))
		delete(q, "verified")
		delete(q, "pass")
		q["retryRecognition"] = true
		e.x.reader.call(t, verifyPath+"item/verify", q, 200)
	}
	require.EqualValues(t, 2, sock.conns.Load())
	require.Equal(t, 2, e.x.db.Client.HcmPerRecognition.Query().CountX(e.x.ctx))
}
