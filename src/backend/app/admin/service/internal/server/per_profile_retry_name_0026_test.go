// 资料更正补上核对人后仍沿用原来的审批修订。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPER0026FormalRetryName 无人核对时只冻结候选，补人后原经办重派，不能提前采用。
func TestPER0026FormalRetryName(t *testing.T) {
	x := startProfileNameFormal26(t)
	revokeCheckName28(t, x)
	_, candidate, out := submitMatchingName26(t, x)
	rows := activeNameRows28(t, x, parseRevision26(t, out))
	require.Len(t, rows, 1)
	require.Equal(t, "BLOCKED", rows[0].State)
	x.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 409)
	// 补人前仍没有独立核对来源，不能先签重派预览或改变原代。
	x.reader.call(t, approvalPath+"preview", approvalAction(out, "REDISPATCH"), 409)
	require.Equal(t, "BLOCKED", x.db.Client.HcmPerReview.GetX(x.ctx, rows[0].ID).State)
	// 只改变人员授权，同名组、在职人员和审批步骤均未改变。
	perDirect(t, x.fixture, x.account, "checkName")
	sent := approvalConfirm(t, x.reader, approvalAction(out, "REDISPATCH"))
	require.Equal(t, out["revisionId"], sent["revisionId"])
	require.Equal(t, "INVALID", x.db.Client.HcmPerReview.GetX(x.ctx, rows[0].ID).State)
	requireRetryConclusion26(t, x, candidate, rows[0].ID)
	require.Equal(t, "APPROVED", approvalConfirm(t, x.checker, approvalAction(sent, "APPROVE"))["state"])
}

// requireRetryConclusion26 新旧核对行属于同一修订，以真实任务回执区分代次和结论。
func requireRetryConclusion26(t *testing.T, x *formal0037, candidate, old int64) {
	t.Helper()
	task := openSingleNameTask28(t, x)
	require.Equal(t, candidate, task.CandidateId)
	require.NotEqual(t, old, task.ReviewId)
	require.NotEmpty(t, task.Originals)
	profileNameHTTP26(x)
	decideName28(t, x.checker, task)
	// 旧行只保留历史，只有新一代通过。
	fresh := x.db.Client.HcmPerReview.GetX(x.ctx, task.ReviewId)
	require.Greater(t, *fresh.MatchEpoch, *x.db.Client.HcmPerReview.GetX(x.ctx, old).MatchEpoch)
	require.Equal(t, "PASSED", fresh.State)
	require.Equal(t, "DIFFERENT", *fresh.Verdict)
}
