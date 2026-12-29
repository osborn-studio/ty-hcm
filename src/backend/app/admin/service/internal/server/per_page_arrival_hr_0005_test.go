// 经办 HR 的确认到岗和原件读取应按同一到岗职责核验。
package server_test

import (
	"github.com/stretchr/testify/require"
	"testing"
)

// TestPERPage0005ArrivalHR 只有获到岗执行和证件原件权的经办能进入查验页。
func TestPERPage0005ArrivalHR(t *testing.T) {
	e := startE2EFormal(t, e2eMode{mode: "SELF"})
	e2eFillSelf(t, &e)
	e2eVerifyOriginals(t, &e)
	e2eNameReview(t, &e)
	e2eSubmitAndApprove(t, &e)
	require.Contains(t, pageList1(t, e.x.reader, "entries", object{})["actions"], "ARRIVED")
	// 仅按到岗列交付证件，银行卡不得混入。
	q := object{"caseId": e.caseID, "purpose": "ARRIVAL"}
	out := e.x.reader.call(t, verifyPath+"read", q, 200)
	require.NotEmpty(t, out["originals"])
	for _, item := range out["originals"].([]any) {
		require.NotEqual(t, "BANK_CARD", item.(object)["category"])
	}
	arg := object{"caseId": e.caseID, "assetId": e.photos["ID_BOTH"].id, "edition": e.photos["ID_BOTH"].edition}
	e.x.reader.call(t, verifyPath+"material/view", arg, 200)
	e.x.checker.call(t, verifyPath+"read", q, 403)
}
