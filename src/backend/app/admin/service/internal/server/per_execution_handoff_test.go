// 终止后接任人只可在已获权的账套中重建原单。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPERExecutionHandoff 接手不移交旧经办人材料，必须重新准备并审批。
func TestPERExecutionHandoff(t *testing.T) {
	a := approvalWith(t, executionItems)
	other := a.approvalAgent(t, "entry")
	perDirect(t, a.fixture, a.account, "terminate")
	p := entryProbe()
	p.install(a.reader)
	p.install(a.checker)
	out := executionReady(t, a)
	p.facts.Arrived, p.facts.Permanent = false, true
	blocked := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	done := approvalConfirm(t, a.checker, endRequest(blocked))
	fresh := approvalConfirm(t, other, entryAction(done, "REOPEN"))
	// 接任人不能自动取得旧资料的原件或可编辑字段。
	q := matchRequest()
	q["revisionId"], q["revisionNo"], q["expectedVersion"] = fresh["revisionId"], fresh["revisionNo"], fresh["version"]
	read := other.call(t, draftPath+"read", q, 200)
	if sizeOf(read["materials"]) != 0 || read["data"].(object)["staffNo"] == "0007" || a.db.Client.HcmRevision.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 2 {
		t.Fatal("重开泄露原资料或覆盖历史")
	}
}
