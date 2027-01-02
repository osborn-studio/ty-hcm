// 合并后更正手机号、姓名和证件，两家公司须同时换成新值，被并档案不得留着旧版。
package server_test

import (
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
)

// phone84 在主档上直接改手机号。
func (c *pairCards84) phone84(t *testing.T) {
	t.Helper()
	read := object{"personId": c.read["personId"], "field": "PHONE"}
	basis := c.x.reader.call(t, profilePath26+"basis", read, 200)
	in := object{"personId": read["personId"], "requestId": rand.Text(), "basis": basis["basis"], "region": "86", "phone": "139-0000-9988", "reason": "本人到店更新"}
	require.Equal(t, "APPLIED", c.x.reader.call(t, profilePath26+"phone", in, 200)["state"])
}

// field84 按公司从名册详情读取指定字段。
func (c *mergedCard84Case) field84(t *testing.T, company, field string) any {
	t.Helper()
	c.endExtra84(t)
	q := object{"day": c.x.day, "tab": "ACTIVE", "filters": object{"company": company}}
	page := c.x.reader.call(t, dailyPath61+"list", q, 200)
	// 同公司的上级不在本案姓名内。
	for _, raw := range page["items"].([]any) {
		row := raw.(object)
		for _, name := range c.names {
			if row["fields"].(object)["name"] == name {
				q["snapshot"], q["key"] = page["snapshot"], row["key"]
			}
		}
	}
	require.NotEmpty(t, q["key"])
	item := c.x.reader.call(t, dailyPath61+"detail", q, 200)["items"].([]any)[0].(object)
	// 证件号默认遮住，按公司定位后点「查看」取得现行号码。
	if maskCodes16[field] != "" {
		return c.x.openMasked16(t, q, item, field)
	}
	return item["fields"].(object)[field]
}

// retired84 被并档案在这一项上不再有在用版，主档只有一版。
func (c *pairCards84) retired84(t *testing.T, field string) {
	t.Helper()
	rows := c.x.db.Client.HcmPerProfile.Query().Where(p.PersonIDIn(c.a.ID, c.b.ID), p.FieldCode(field), p.ActiveUntilIsNil()).AllX(c.x.ctx)
	require.Len(t, rows, 1)
	require.Equal(t, c.b.ID, rows[0].PersonID)
}

// TestPER84MergedPhone 改手机号后两家公司都显示新号。
func TestPER84MergedPhone(t *testing.T) {
	c := mergePair84(t, cardless84{})
	c.phone84(t)
	for _, company := range []string{"co1", "co2"} {
		require.Equal(t, "+8613900009988", c.field84(t, company, "phone"), company)
	}
	c.retired84(t, "PHONE")
}

// identityPair84 合并档案上另发布资料更正规则，更正仍由两人办理。
func identityPair84(t *testing.T) *pairCards84 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: func(rows []object) []object { return detailCatalog5(pairCatalog29(profileCatalog26(rows))) }})
	a, b := pairPeople29(t, x)
	pairOffice29(t, x)
	q := object{"kind": "MERGE", "fromNumber": a.PersonNo, "toNumber": b.PersonNo, "objectId": "a", "reason": "合成同人核对", "requestId": rand.Text()}
	merged := pairApply29(t, x, q)
	require.Equal(t, "APPLIED", merged["execution"])
	profileRule26(t, x)
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	base := &mergedCard84Case{x: x, read: object{"personId": fmt.Sprint(b.ID)}, names: []string{a.DisplayName, b.DisplayName}}
	return &pairCards84{mergedCard84Case: base, a: a, b: b, merged: merged}
}

// correct84 经办提交、另一人批准一次更正。
func (c *pairCards84) correct84(t *testing.T, field string) {
	t.Helper()
	out := c.x.reader.call(t, profilePath26+"identity", c.x.identityInputFor26(t, c.b.ID, field, nil), 200)
	require.Equal(t, "APPROVED", approvalConfirm(t, c.x.checker, approvalAction(out, "APPROVE"))["state"])
	c.retired84(t, field)
}

// TestPER84MergedDocument 更正证件后两家公司都显示新号码。
func TestPER84MergedDocument(t *testing.T) {
	c := identityPair84(t)
	c.correct84(t, "ID")
	for _, company := range []string{"co1", "co2"} {
		require.Equal(t, document0037(90), c.field84(t, company, "identity.number"), company)
	}
}

// TestPER84MergedName 更正姓名后两家公司都显示新名。
func TestPER84MergedName(t *testing.T) {
	c := identityPair84(t)
	c.correct84(t, "NAME")
	c.names = append(c.names, "合成更正姓名")
	for _, company := range []string{"co1", "co2"} {
		require.Equal(t, "合成更正姓名", c.field84(t, company, "name"), company)
	}
}
