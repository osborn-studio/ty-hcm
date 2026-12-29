// 当前核验人明示查看才可取得本版读数，按解封件次留痕。
package server_test

import (
	"github.com/stretchr/testify/require"
	logrow "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"testing"
)

// TestPERPage0003Reading 识别停用、合成识别、普通回读和重复查看。
func TestPERPage0003Reading(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	f := e.prepareSelf(t)
	e.declareSelf(t, f)
	manual := e.verification(t, "PENDING")
	require.Equal(t, "请人工核对", manual["recognitionMessage"])
	require.NotContains(t, manual, "recognizedValues")
	worker, _ := e.localWorker36(t)
	require.Equal(t, 7, mustRound22(t, worker, e.x.ctx))
	checkReadLog3(t, &e)
}

// checkReadLog3 本人及普通状态回读不能拿到原文。
func checkReadLog3(t *testing.T, e *e2eCase) {
	t.Helper()
	status := e.x.reader.call(t, verifyPath+"read", object{"caseId": e.caseID}, 200)
	require.NotContains(t, status, "recognizedValues")
	count := func() int {
		return e.x.db.Client.HcmPerViewLog.Query().Where(logrow.FieldCode("READING"), logrow.Purpose("DETAIL")).CountX(e.x.ctx)
	}
	before := count()
	for i := 1; i <= 2; i++ {
		view := e.verification(t, "PENDING")
		require.Contains(t, view, "recognizedValues")
		require.Equal(t, "合成姓名", view["recognizedValues"].(object)["name"])
		require.Equal(t, before+7*i, count())
	}
}
