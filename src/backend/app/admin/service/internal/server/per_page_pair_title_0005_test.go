// 审批页从真实合并与拆回申请核对工作台方向。
package server_test

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPERPage0005PairTitle 同一双档先合后拆，各页签显示的方向必须与审批详情一致。
func TestPERPage0005PairTitle(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pairCatalog29})
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成归属核对", "requestId": rand.Text()}
	merged := approvePairTitle5(t, x, q, "合并档案")
	// 撤销沿用原合并修订，转出方与保留方对调。
	split := object{"kind": "SPLIT", "fromNumber": b.PersonNo, "toNumber": a.PersonNo, "objectId": "a", "reason": "合成撤销", "requestId": rand.Text(), "mergeRevisionId": merged["revisionId"]}
	approvePairTitle5(t, x, split, "撤销误合并")
}

// approvePairTitle5 经办、审批和已办在各自账户下核对同一单据。
func approvePairTitle5(t *testing.T, x *formal0037, q object, title string) object {
	t.Helper()
	draft := x.reader.call(t, pairPath29+"open", q, 200)
	sent := pairReview29(t, x.reader, draft, "SUBMIT")
	id := sent["caseId"].(string)
	detail := x.checker.call(t, comparePath, compareQuery(sent), 200)["comparison"].(object)
	require.Equal(t, q["kind"], detail["kind"])
	mine := e2eDesk(t, x.reader, "mine", id)
	pending := e2eDesk(t, x.checker, "pending", id)
	ap := pairReview29(t, x.checker, sent, "APPROVE")
	handled := e2eDesk(t, x.checker, "handled", id)
	// 保留归属审批路由，具体方向由同一修订的类型确定。
	for _, row := range []object{mine, pending, handled} {
		require.Equal(t, title, row["title"])
		require.Equal(t, "RESOLUTION", row["kind"])
		require.Equal(t, q["kind"], row["documentKind"])
	}
	return approvalConfirm(t, x.checker, entryAction(ap, "DISPATCH"))
}
