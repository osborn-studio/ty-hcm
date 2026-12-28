// P53、P54 从本人照片归单开始验证本机识别与经办核验的实际衔接。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/service"
)

// TestPER0036VerifyWorkerHTTP 识别先于或晚于本人声明均须保留当前项的已知差异。
func TestPER0036VerifyWorkerHTTP(t *testing.T) {
	for _, stage := range []string{"FILL", "VERIFY"} {
		t.Run(stage, func(t *testing.T) {
			e := startE2EFormal(t, e2eMode{mode: "SELF"})
			f := e.prepareSelf(t)
			worker, sock := e.localWorker36(t)
			// 对照两种实际时序，声明不能令未改动的照片重复识别。
			if stage == "VERIFY" {
				e.declareSelf(t, f)
			}
			require.Equal(t, 7, mustRound22(t, worker, e.x.ctx))
			if stage == "FILL" {
				e.declareSelf(t, f)
			}
			require.Zero(t, mustRound22(t, worker, e.x.ctx))
			require.EqualValues(t, 7, sock.conns.Load())
			e.checkReading36(t)
		})
	}
}

// checkReading36 机器提示只给获准核验人，确认已看原件仍不能免去说明。
func (e *e2eCase) checkReading36(t *testing.T) {
	t.Helper()
	status := e.x.reader.call(t, verifyPath+"read", object{"caseId": e.caseID}, 200)
	require.Empty(t, readingItem36(t, status, "name")["recognitionHint"])
	view := e.verification(t, "PENDING")
	item := readingItem36(t, view, "name")
	require.Equal(t, "DIFFERENCE", item["recognitionHint"])
	// 只允许传回提示码，不能带出机器识别的姓名。
	require.NotContains(t, fmt.Sprint(item), "合成姓名")
	q := itemRequest36(view["target"].(object), "name", int32(item["generation"].(float64)))
	e.checkOriginal(t, "name", q)
	e.x.reader.call(t, verifyPath+"item/verify", q, 400)
	q["explanation"] = "核看本人证件，确认姓名识别有误"
	e.x.reader.call(t, verifyPath+"item/verify", q, 200)
}

// readingItem36 从实际回读的核验项目取得指定项的代次与提示。
func readingItem36(t *testing.T, view object, key string) object {
	t.Helper()
	for _, raw := range view["items"].([]any) {
		if item := raw.(object); item["item"] == key {
			return item
		}
	}
	t.Fatal("缺少核验项", key)
	return nil
}

// localWorker36 共用正式材料仓储，仅将本机识别端点替换为合成读数。
func (e *e2eCase) localWorker36(t *testing.T) (*service.RecognitionWorker, *syntheticRecognition22) {
	t.Helper()
	sock := startSyntheticRecognition22(t, normalReplies22())
	cfg := service.PaddleOCR(sock.dir, true)
	return service.NewRecognitionWorker(e.x.db.Client, e.x.platform.Materials, cfg, time.Minute), sock
}

// TestPER0036ReadingNameHTTP 改姓名触发证件姓名和持卡人重新识别，保留未改项的提示。
func TestPER0036ReadingNameHTTP(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	f := e.prepareSelf(t)
	worker, _ := e.localWorker36(t)
	require.Equal(t, 7, mustRound22(t, worker, e.x.ctx))
	// 姓名改为与合成读数相同，其他项目和照片均不变。
	q := e2eTarget(e.selfView(t, f))
	q["values"], q["mask"] = object{"name": "合成姓名"}, []string{"name"}
	f.call(t, "my-entry/save", q, 200)
	e.declareSelf(t, f)
	require.Equal(t, 2, mustRound22(t, worker, e.x.ctx))
	view := e.verification(t, "PENDING")
	// 持卡人和姓名不再沿用旧差异，卡号仍须人工核查，疑项排在前面。
	require.Equal(t, "MATCH", readingItem36(t, view, "name")["recognitionHint"])
	require.Equal(t, "MATCH", readingItem36(t, view, "bank.holder")["recognitionHint"])
	require.Equal(t, "BLURRED", readingItem36(t, view, "bank.number")["recognitionHint"])
	require.Equal(t, "MATCH", readingItem36(t, view, "identity.expiry")["recognitionHint"])
	require.NotEqual(t, "name", view["items"].([]any)[0].(object)["item"])
}
