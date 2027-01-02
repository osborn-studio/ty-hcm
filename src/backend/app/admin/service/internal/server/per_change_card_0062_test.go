// 换卡与名册共用当前工作下的资料用途，核准前不能提前展示新卡。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0062ChangedCard 从正式入职、提交换卡到独立核对，逐次用名册定位同一员工。
func TestPER0062ChangedCard(t *testing.T) {
	catalog := func(rows []object) []object { return cardCatalog27(dailyCatalog61(rows)) }
	x := startFormalWith0037(t, formalOptions0037{Extend: catalog})
	x.changeCard62(t)
}

// changeCard62 从入职至换卡撤权使用同一企业。
func (x *formal0037) changeCard62(t *testing.T) {
	t.Helper()
	job := x.employ0037(t, formalApplicant0037{Name: "合成换卡", Card: "000001234567"})
	grant := perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	perDirect(t, x.fixture, x.account, "card_check")
	read := object{"personId": fmt.Sprint(job.PersonID)}
	basis := x.reader.call(t, cardPath27+"basis", read, 200)
	out := x.submitCard27(t, job.PersonID, read, basis)
	// 核对人查看原照、确认后才允许切换整卡。
	x.checkChangedCard62(t, "合成银行", "000001234567")
	item := x.cardItem27(t, x.checker, read, out)
	x.viewCard27(t, item, read)
	require.Equal(t, "APPLIED", x.checker.call(t, cardPath27+"confirm", cardConfirm27(read, item), 200)["state"])
	q := x.checkChangedCard62(t, "工商银行", "0000123412341234")
	// 单独撤销经办查阅，保留换卡写权也不能复用原页。
	revokeEntry(t, x.fixture, x.maker.User.UserID, grant)
	x.reader.call(t, dailyPath61+"detail", q, 403)
	x.reader.call(t, maskReveal16, maskQuery16(q, "bank.number"), 403)
}

// checkChangedCard62 列表禁止输出卡号，详情只给后四位，点「查看」后的完整前导零须和开户行属于同一版。
func (x *formal0037) checkChangedCard62(t *testing.T, bank, number string) object {
	t.Helper()
	q := object{"day": x.day, "tab": "ACTIVE", "search": "合成换卡"}
	page := x.reader.call(t, dailyPath61+"list", q, 200)
	require.Equal(t, float64(1), page["total"])
	row := page["items"].([]any)[0].(object)
	require.NotContains(t, row["fields"], "bank.number")
	q["snapshot"], q["key"] = page["snapshot"], row["key"]
	detail := x.reader.call(t, dailyPath61+"detail", q, 200)
	item := detail["items"].([]any)[0].(object)
	require.Equal(t, bank, item["fields"].(object)["bank.name"])
	require.Equal(t, number, x.openMasked16(t, q, item, "bank.number"))
	return q
}
