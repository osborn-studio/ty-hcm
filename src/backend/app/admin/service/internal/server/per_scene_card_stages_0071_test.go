package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0071CardStages 员工详情在待核和退回阶段读原卡，独立批准后才读新卡。
func TestPER0071CardStages(t *testing.T) {
	catalog := func(rows []object) []object { return cardCatalog27(dailyCatalog61(rows)) }
	x := startFormalWith0037(t, formalOptions0037{Extend: catalog})
	job := x.employ0037(t, formalApplicant0037{Name: "合成换卡", Card: "000001234567"})
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "handle")
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "card_edit")
	perDirect(t, x.fixture, x.account, "card_check")
	read := object{"personId": fmt.Sprint(job.PersonID)}
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	out := x.submitCard27(t, job.PersonID, read, basis)
	// 待核不得提前展示新卡。
	x.checkChangedCard62(t, "合成银行", "000001234567")
	item := x.cardItem27(t, x.checker, read, out)
	back := object{"requestId": rand.Text(), "personId": read["personId"], "generation": item["generation"], "reviewId": item["reviewId"], "basis": item["basis"], "reason": "请补充卡照"}
	require.Equal(t, "RETURNED", x.checker.call(t, cardPath27+"return", back, 200)["state"])
	// 退回仍读原卡，重新受理后由另一位 HR 核看批准。
	x.checkChangedCard62(t, "合成银行", "000001234567")
	approveCard66(t, x, job.PersonID, read)
}

// approveCard66 重新受理退回稿，独立核看后才展示新卡。
func approveCard66(t *testing.T, x *formal0037, person int64, read object) {
	t.Helper()
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	out := x.submitCard27(t, person, read, basis)
	item := x.cardItem27(t, x.checker, read, out)
	x.viewCard27(t, item, read)
	require.Equal(t, "APPLIED", x.checker.call(t, cardPath27+"confirm", cardConfirm27(read, item), 200)["state"])
	x.checkChangedCard62(t, "工商银行", "0000123412341234")
}
