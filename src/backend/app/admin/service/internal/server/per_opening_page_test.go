// 图 35 用独立合成账套验证启用名单的正式入口。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// TestPERPage0004OpeningTemplate 下载核准模板，只交付空表头。
func TestPERPage0004OpeningTemplate(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	openingFile60(t, x)
	q := object{"objectId": "a", "templateKey": "rule-HISTORY", "requestId": rand.Text()}
	// 提交人下载，核对资格不能代替提交资格。
	x.checker.call(t, openingPath60+"template", q, 403)
	out := x.reader.call(t, openingPath60+"template", q, 200)
	raw, err := base64.StdEncoding.DecodeString(out["content"].(string))
	require.NoError(t, err)
	// 逐列检查核准版本。
	sheets, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	require.Len(t, sheets, 1)
	require.Len(t, sheets[0].Rows, 1)
	require.True(t, perfile.OpeningLayout.MatchesTemplate("HISTORY", 1, sheets[0].Rows[0]))
}

// pageOpeningFile 按合成工作簿追加其他在职人员。
func pageOpeningFile(t *testing.T, x *formal0037, extra ...[]string) object {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(openingFile60(t, x))
	require.NoError(t, err)
	sheets, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	// 保留表头、首人和原始物理顺序。
	sheets[0].Rows = append(sheets[0].Rows, extra...)
	raw, err = perfile.Workbook(sheets)
	require.NoError(t, err)
	return openingRequest60("rule-HISTORY", base64.StdEncoding.EncodeToString(raw))
}

// TestPERPage0004OpeningPreview 同名不同证件分别计数，重复号按行指出改法。
func TestPERPage0004OpeningPreview(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	q := pageOpeningFile(t, x, openingNameRow60("合成上级", "0009", "000099"), openingNameRow60("合成其他", "0009", "000100"))
	out := x.reader.call(t, openingPath60+"preview", q, 200)
	require.Equal(t, float64(3), out["total"])
	require.Equal(t, float64(1), out["eligible"])
	require.Equal(t, float64(2), out["invalid"])
	// 两行都必须定位，不能回传证件和工资。
	issues := out["issues"].([]any)
	require.Len(t, issues, 2)
	for i, r := range issues {
		v := r.(map[string]any)
		require.Equal(t, float64(i+3), v["row"])
		require.NotEmpty(t, v["name"])
		require.Contains(t, v["problem"], "原工号")
		require.NotEmpty(t, v["fix"])
	}
}

// TestPERPage0004OpeningQueue 两家公司在同一人组，核对人看待办、原件并留痕。
func TestPERPage0004OpeningQueue(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	q := openingRequest60("rule-HISTORY", pairOpening60(t, x))
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	sent := x.reader.call(t, openingPath60+"submit", q, 200)
	// 提交人没有自核待办。
	ask := object{"objectId": "a", "page": 1, "size": 20}
	require.Empty(t, x.reader.call(t, openingPath60+"list", ask, 200)["items"])
	before := x.db.Client.HcmPerViewLog.Query().CountX(x.ctx)
	list := x.checker.call(t, openingPath60+"list", ask, 200)
	item := list["items"].([]any)[0].(map[string]any)
	require.Equal(t, float64(1), item["people"])
	require.NotEmpty(t, item["submitter"])
	require.NotEmpty(t, item["submittedAt"])
	require.Equal(t, "录入在职员工", item["title"])
	checkOpeningDetail(t, x, item, sent)
	require.GreaterOrEqual(t, x.db.Client.HcmPerViewLog.Query().CountX(x.ctx), before+2)
}

// checkOpeningDetail 跨公司分组不可只取第一页中的一行。
func checkOpeningDetail(t *testing.T, x *formal0037, item, sent object) {
	ask := object{"objectId": "a", "batchKey": item["batchKey"], "page": 1, "size": 1}
	x.reader.call(t, openingPath60+"detail", ask, 403)
	got := x.checker.call(t, openingPath60+"detail", ask, 200)
	people := got["items"].([]any)
	require.Len(t, people, 1)
	p := people[0].(map[string]any)
	require.Equal(t, sent["groupId"], p["groupId"])
	require.Equal(t, sent["snapshot"], p["snapshot"])
	// 核对所需证件按原文返回，工资及银行卡不得出现。
	rows := p["rows"].([]any)
	require.Len(t, rows, 2)
	fields := rows[0].(map[string]any)["fields"].(map[string]any)
	require.Equal(t, "0008", fields["staffNo"])
	require.Equal(t, "000007", fields["identity.number"])
	require.NotContains(t, fields, "salary")
	require.NotContains(t, fields, "bank.number")
}

// TestPERPage0004OpeningDecisions 原件按证件拆组，同名分别核对，退回后可以再送。
func TestPERPage0004OpeningDecisions(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	q := pageOpeningFile(t, x, openingNameRow60("合成上级", "0009", "000099"))
	preview := x.reader.call(t, openingPath60+"preview", q, 200)
	require.Equal(t, float64(2), preview["eligible"])
	q["snapshot"] = preview["snapshot"]
	// 以同一预检文件逐人送核，不让浏览器改动原行。
	for _, row := range preview["eligibleRows"].([]any) {
		q["firstRow"] = row
		sent := x.reader.call(t, openingPath60+"submit", q, 200)
		require.Equal(t, "PENDING", sent["state"])
		require.Equal(t, sent, x.reader.call(t, openingPath60+"submit", q, 200))
	}
	decideOpeningPage(t, x, q)
}

// decideOpeningPage 一人待改、一人采用，独立回执均可回读。
func decideOpeningPage(t *testing.T, x *formal0037, q object) {
	ask := object{"objectId": "a", "page": 1, "size": 20}
	list := x.checker.call(t, openingPath60+"list", ask, 200)
	require.Len(t, list["items"], 1)
	item := list["items"].([]any)[0].(object)
	require.Equal(t, float64(2), item["people"])
	ask["batchKey"] = item["batchKey"]
	people := x.checker.call(t, openingPath60+"detail", ask, 200)["items"].([]any)
	require.Len(t, people, 2)
	// 先退回待改的人，原核对协议仍要求退回理由。
	a, b := people[0].(object), people[1].(object)
	require.Equal(t, true, a["sameName"])
	require.Equal(t, true, b["sameName"])
	returnOpeningPage(t, x, openingCheck60(a), ask)
	require.Equal(t, "APPLIED", x.checker.call(t, openingPath60+"review", openingCheck60(b), 200)["state"])
	require.Equal(t, 1, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
}

// returnOpeningPage 退回原因只给提交人，重新录入使用新请求号。
func returnOpeningPage(t *testing.T, x *formal0037, check, ask object) {
	check["decision"] = "RETURN"
	x.checker.call(t, openingPath60+"review", check, 400)
	check["returnReason"] = "请核实原号"
	require.Equal(t, "RETURNED", x.checker.call(t, openingPath60+"review", check, 200)["state"])
	ask["returned"] = true
	people := x.reader.call(t, openingPath60+"detail", ask, 200)["items"].([]any)
	require.Equal(t, "请核实原号", people[0].(object)["returnReason"])
}
