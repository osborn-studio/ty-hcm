// 两份档案合并前各有同一张卡，合并后换卡须能核看原照，并让两家公司同时换新。
package server_test

import (
	"crypto/rand"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER58MergedCardPhoto 合并档案的核对人能取到新卡照和原卡号。
func TestPER58MergedCardPhoto(t *testing.T) {
	c := mergedCard84(t)
	req := object{"personId": c.read["personId"], "reviewId": c.item["reviewId"], "generation": c.item["generation"]}
	shot := c.x.checker.call(t, cardPath27+"photo", req, 200)
	require.NotEmpty(t, shot["content"])
	require.Equal(t, "000012345678", shot["oldNumber"])
}

// TestPER58MergedCardWorks 核准后两家公司的名册详情都显示新卡，被并档案不得留着旧卡。
func TestPER58MergedCardWorks(t *testing.T) {
	c := mergedCard84(t)
	x := c.x
	x.viewCard27(t, c.item, c.read)
	require.Equal(t, "APPLIED", x.checker.call(t, cardPath27+"confirm", cardConfirm27(c.read, c.item), 200)["state"])
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	for _, company := range []string{"co1", "co2"} {
		require.Equal(t, "0000123412341234", c.number84(t, company), company)
	}
}

// mergedCard84Case 已合并档案上的一份待核换卡。
type mergedCard84Case struct {
	x     *formal0037
	names []string // 合并双方建档时的姓名
	read  object   // 根档案定位
	item  object   // 待核任务
}

// mergedCard84 先分别入职，再双人合并，由根档案提交新卡。
func mergedCard84(t *testing.T) *mergedCard84Case {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: func(rows []object) []object { return detailCatalog5(cardCatalog27(pairCatalog29(rows))) }})
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成同人核对", "requestId": rand.Text()}
	require.Equal(t, "APPLIED", pairApply29(t, x, q)["execution"])
	c := &mergedCard84Case{x: x, read: object{"personId": fmt.Sprint(b.ID)}, names: []string{a.DisplayName, b.DisplayName}}
	perDirect(t, x.fixture, x.maker.User.UserID, "card_edit")
	perDirect(t, x.fixture, x.account, "card_check")
	basis := x.reader.call(t, cardPath27+"basis", c.read, 200)
	out := x.submitCard27(t, b.ID, c.read, basis)
	c.item = x.cardItem27(t, x.checker, c.read, out)
	return c
}

// number84 按公司定位原工作，核对详情的后四位后点「查看」读取当前卡号，没有卡时为空。同公司的上级不在本案姓名内。
func (c *mergedCard84Case) number84(t *testing.T, company string) any {
	t.Helper()
	c.endExtra84(t)
	q := object{"day": c.x.day, "tab": "ACTIVE", "filters": object{"company": company}}
	page := c.x.reader.call(t, dailyPath61+"list", q, 200)
	for _, raw := range page["items"].([]any) {
		row := raw.(object)
		if slices.Contains(c.names, fmt.Sprint(row["fields"].(object)["name"])) {
			q["snapshot"], q["key"] = page["snapshot"], row["key"]
		}
	}
	require.NotEmpty(t, q["key"])
	item := c.x.reader.call(t, dailyPath61+"detail", q, 200)["items"].([]any)[0].(object)
	return c.x.openMasked16(t, q, item, "bank.number")
}
