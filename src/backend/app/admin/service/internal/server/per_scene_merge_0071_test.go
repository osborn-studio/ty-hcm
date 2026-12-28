package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0071CardBeforeMerge 两家公司在用卡不同，须先独立核准换卡才能选用被并方证件。
func TestPER0071CardBeforeMerge(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: func(rows []object) []object { return cardCatalog27(pairCatalog29(rows)) }})
	a := x.employ0037(t, formalApplicant0037{Card: "000012345678"})
	b := x.employ0037(t, formalApplicant0037{Company: "co2", Bank: "工商银行", Card: "0000123412341234"})
	pairOffice29(t, x)
	people := x.db.Client.HcmPerPerson
	q := object{"kind": "MERGE", "fromNumber": people.GetX(x.ctx, a.PersonID).PersonNo, "toNumber": people.GetX(x.ctx, b.PersonID).PersonNo, "objectId": "a", "reason": "合成换卡核对", "requestId": rand.Text()}
	draft := x.reader.call(t, pairPath29+"open", q, 200)
	x.reader.call(t, pairPath29+"inspect", object{"caseId": draft["caseId"], "revisionId": draft["revisionId"]}, 409)
	require.Nil(t, people.GetX(x.ctx, a.PersonID).CanonicalID)
	// 不复用失败预览，按新卡重新核对两边原件。
	x.changeCard71(t, a.PersonID)
	require.Equal(t, draft["caseId"], x.reader.call(t, pairPath29+"open", q, 200)["caseId"])
	require.Equal(t, "APPLIED", pairChoice29("FROM").apply(t, x, q)["execution"])
	require.Equal(t, b.PersonID, *people.GetX(x.ctx, a.PersonID).CanonicalID)
	pairNumbers29(t, x, b.PersonID, b.PersonID)
}

// changeCard71 从现有雇佣取本人原件，由另一位获权 HR 实际核看后通过。
func (x *formal0037) changeCard71(t *testing.T, person int64) {
	perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	perDirect(t, x.fixture, x.account, "card_check")
	read := object{"personId": fmt.Sprint(person)}
	old := x.cardCurrent27(t, person)
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	out := x.submitCard27(t, person, read, basis)
	item := x.cardItem27(t, x.checker, read, out)
	require.Equal(t, old.ID, x.cardCurrent27(t, person).ID)
	x.viewCard27(t, item, read)
	reply := x.checker.call(t, cardPath27+"confirm", cardConfirm27(read, item), 200)
	require.Equal(t, "APPLIED", reply["state"])
	require.NotEqual(t, old.ID, x.cardCurrent27(t, person).ID)
}
