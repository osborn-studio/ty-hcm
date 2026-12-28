// 同名核对尚未办完的资料更正也可回退换稿。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
)

// TestPER0026FormalReopenName 退回或撤回时旧待办失效，新修订按提交时的新组核对。
func TestPER0026FormalReopenName(t *testing.T) {
	for _, action := range []string{"RETURN", "WITHDRAW"} {
		t.Run(action, func(t *testing.T) { reopenName26(t, action) })
	}
}

// reopenName26 按实际审批身份退回，再由原经办重送原稿。
func reopenName26(t *testing.T, action string) {
	x := startProfileNameFormal26(t)
	_, candidate, out := submitMatchingName26(t, x)
	task := openSingleNameTask28(t, x)
	q, who := approvalAction(out, action), x.reader
	if action == "RETURN" {
		who = x.checker
		q["reason"] = "需重新核对同名"
	}
	next := approvalConfirm(t, who, q)
	// 历史核对行留存，旧池与原件链接均不可继续使用。
	require.Equal(t, "INVALID", x.db.Client.HcmPerReview.GetX(x.ctx, task.ReviewId).State)
	require.Zero(t, x.db.Client.HcmPerTaskPool.Query().Where(hcmpertaskpool.ReviewID(task.ReviewId), hcmpertaskpool.ClosedAtIsNil()).CountX(x.ctx))
	x.checker.call(t, "enterprise-personnel/names/original", object{"reviewId": fmt.Sprint(task.ReviewId), "candidateId": fmt.Sprint(candidate), "assetId": fmt.Sprint(task.Originals[0].AssetId)}, 403)
	sent := approvalConfirm(t, x.reader, approvalAction(next, "SUBMIT"))
	require.NotEqual(t, out["revisionId"], sent["revisionId"])
	checkNameTask26(t, x, candidate, sent)
	require.Equal(t, "APPROVED", approvalConfirm(t, x.checker, approvalAction(sent, "APPROVE"))["state"])
}
