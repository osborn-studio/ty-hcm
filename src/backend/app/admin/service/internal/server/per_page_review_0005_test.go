// 核验页在同一次读取中给出当前送审定位、授权按钮和逐项复核事实。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

// TestPERPage0005Review 当前核验人才能读取送审信息。
func TestPERPage0005Review(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	e2eFillSelf(t, &e)
	page := e.verification(t, "PENDING")
	require.Equal(t, "1", page["revisionNo"])
	require.NotEmpty(t, page["expectedVersion"])
	require.NotEmpty(t, page["submittedAt"])
	require.Contains(t, page["actions"], "VERIFY")
	require.NotContains(t, page["actions"], "SUBMIT")
	// 未保存核验时还不能派单，这不表示本店没有合格审批人。
	require.NotContains(t, page["blockers"], "APPROVER")
	require.Equal(t, "NONE", page["duplicate"])
	require.NotContains(t, page, "staffNo")
	require.NotEmpty(t, page["numberStatus"])
	require.Contains(t, page, "positionFree")
	// 已核项须显示核验人。
	e2eVerifyOriginals(t, &e)
	page = e.verification(t, "PASSED")
	require.NotEmpty(t, readingItem36(t, page, "phone")["reviewer"])
	require.NotContains(t, page["blockers"], "APPROVER")
	require.Contains(t, page["actions"], "SUBMIT", "阻断 %v 工号 %v 余额 %v", page["blockers"], page["numberStatus"], page["positionFree"])
	denied := e.x.checker.call(t, verifyPath+"read", object{"caseId": e.caseID, "purpose": "VERIFY"}, 403)
	require.NotContains(t, denied, "actions")
}

// TestPERPage0005EntryDetail 详情按本次授权取得审批动作和代次。
func TestPERPage0005EntryDetail(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	e2eFillSelf(t, &e)
	page := e.x.reader.call(t, verifyPath+"read", object{"caseId": e.caseID, "purpose": "DETAIL"}, 200)
	require.Equal(t, "1", page["revisionNo"])
	require.Equal(t, float64(0), page["generation"])
	require.Contains(t, page["actions"], "VERIFY")
	require.NotContains(t, page, "recognizedValues")
}

// TestPERPage0005ReviewZone 核验结论、交件和办理记录共用发单账套时区。
func TestPERPage0005ReviewZone(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	e2eFillSelf(t, &e)
	e2eVerifyOriginals(t, &e)
	page := e.verification(t, "PASSED")
	require.Equal(t, e.x.book.TimeZone, page["zone"])
	item := readingItem36(t, page, "phone")
	for _, value := range []any{item["decidedAt"], page["submittedAt"], page["records"].([]any)[0].(object)["at"]} {
		_, err := time.Parse(time.RFC3339, value.(string))
		require.NoError(t, err)
	}
}
