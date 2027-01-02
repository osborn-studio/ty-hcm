// 图 35 用独立合成账套验证启用名单的正式入口。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/per"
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
	// 核对所需证件按原文返回，银行卡按核准项展示，工资不得出现。
	rows := p["rows"].([]any)
	require.Len(t, rows, 2)
	fields := rows[0].(map[string]any)["fields"].(map[string]any)
	require.Equal(t, "0008", fields["staffNo"])
	require.Equal(t, "00ZK007", fields["identity.number"])
	require.NotContains(t, fields, "salary")
	require.Equal(t, "合成银行", fields["bank.name"])
	require.Equal(t, "000000000001", fields["bank.number"])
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
	decideOpeningPage(t, x)
}

// decideOpeningPage 一人待改、一人采用，独立回执均可回读。
func decideOpeningPage(t *testing.T, x *formal0037) {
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
	// 退回原件已到用途终点，受控原行仍可定位。
	fields := people[0].(object)["rows"].([]any)[0].(object)["fields"].(object)
	require.NotEmpty(t, fields["staffNo"])
	require.NotContains(t, fields, "identity.number")
	revised := openingNameRow60("合成修订", "0019", "000099")
	sent := submitSupplement60(t, x, openingNameContent60(t, revised))
	require.NotEqual(t, check["groupId"], sent["groupId"])
}

// TestPERPage0004OpeningScope 跨账在职员工补缺时，撤销另一店权限后不计人数和名单。
func TestPERPage0004OpeningScope(t *testing.T) {
	x := startFormal0037(t)
	b := setupCrossBook60(t, x)
	seedMatrix12(t, x.approvalEnv, "co2")
	q := book2Supplement60(t, b)
	q["snapshot"] = b.makerUI.call(t, openingPath60+"preview", q, 200)["snapshot"]
	b.makerUI.call(t, openingPath60+"submit", q, 200)
	ask := object{"objectId": "a", "page": 1, "size": 20}
	list := b.checkerUI.call(t, openingPath60+"list", ask, 200)
	require.Len(t, list["items"], 1)
	// 即使已有链接，也必须重新核查现职范围。
	b.revokeIn(t, x.book.ID, x.checkerHR.User.UserID, "enroll_check")
	require.Empty(t, b.checkerUI.call(t, openingPath60+"list", ask, 200)["items"])
	ask["batchKey"] = list["items"].([]any)[0].(object)["batchKey"]
	b.checkerUI.call(t, openingPath60+"detail", ask, 403)
}

// TestPERPage0004OpeningFields 核对明细不返回矩阵隐藏的状态和编制，翻页禁止过期版本。
func TestPERPage0004OpeningFields(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	sent := submitSupplement60(t, x, openingFile60(t, x))
	ask := object{"objectId": "a", "batchKey": sent["snapshot"], "page": 1, "size": 1}
	first := x.checker.call(t, openingPath60+"detail", ask, 200)
	// 修改资料矩阵后，不能用旧版本直接翻页。
	matrix := per.InitialFieldMatrix()
	matrix["handle"]["status"], matrix["handle"]["balance"] = "none", "none"
	(matrixRecord12{4001, "INDEPENDENT", matrix}).save(t, x.approvalEnv)
	ask["version"], ask["page"] = first["version"], 2
	x.checker.call(t, openingPath60+"detail", ask, 409)
	// 第一页重新取当前版本。
	delete(ask, "version")
	ask["page"] = 1
	item := x.checker.call(t, openingPath60+"detail", ask, 200)["items"].([]any)[0].(object)
	fields := item["rows"].([]any)[0].(object)["fields"].(object)
	require.NotContains(t, fields, "status")
	require.NotContains(t, fields, "balance")
	ask["size"] = 101
	x.checker.call(t, openingPath60+"detail", ask, 400)
}

// TestPERPage0004OpeningShortage 同一岗位按人试算，问题行不产生实际占用。
func TestPERPage0004OpeningShortage(t *testing.T) {
	limit := int64(1)
	x := startFormalWith0037(t, formalOptions0037{Limit: &limit})
	openingGrant60(t, x)
	q := pageOpeningFile(t, x, openingNameRow60("合成甲", "0010", "000100"))
	out := x.reader.call(t, openingPath60+"preview", q, 200)
	require.Equal(t, float64(1), out["eligible"])
	require.Equal(t, float64(1), out["invalid"])
	require.Contains(t, out["issues"].([]any)[0].(object)["problem"], "编制")
	// 有问题的行即使直接指定首行也不能提交。
	q["firstRow"], q["snapshot"] = 3, out["snapshot"]
	x.reader.call(t, openingPath60+"submit", q, 409)
	require.Zero(t, x.db.Client.HcmPerSeat.Query().CountX(x.ctx))
}

// TestPERPage0004OpeningOwner 不能把已属于别人且证件不同的原号报成可录入。
func TestPERPage0004OpeningOwner(t *testing.T) {
	x := startFormal0037(t)
	openFirst60(t, x)
	row := openingNameRow60("合成他人", "0008", "000128")
	q := openingRequest60("rule-HISTORY", openingNameContent60(t, row))
	out := x.reader.call(t, openingPath60+"preview", q, 200)
	require.Equal(t, float64(1), out["invalid"])
	require.Contains(t, out["issues"].([]any)[0].(object)["problem"], "原工号")
}

// TestPERPage0004OpeningSelf 核对人出现在名单内时不能阅读或确认本人组。
func TestPERPage0004OpeningSelf(t *testing.T) {
	x, job := prepareMissing60(t, "PHONE")
	sent := submitSupplement60(t, x, supplementFile60(t, missingRow60()))
	p := x.db.Client.HcmPerPerson.GetX(x.ctx, job.PersonID)
	// 现有账号绑定为被核员工，必须在计数前整组排除。
	binding := x.db.Client.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(x.checkerHR.User.UserID)), hcmpersonbinding.EndedAtIsNil()).OnlyX(x.ctx)
	binding.Update().SetPersonKey(p.PersonKey).ExecX(x.ctx)
	ask := object{"objectId": "a", "page": 1, "size": 20}
	require.Empty(t, x.checker.call(t, openingPath60+"list", ask, 200)["items"])
	ask["batchKey"] = sent["snapshot"]
	x.checker.call(t, openingPath60+"detail", ask, 403)
	x.checker.call(t, openingPath60+"review", openingCheck60(sent), 403)
}

// TestPERPage0004OpeningSingle 单人双公司也能按预检返回的首行送核，不要求前端分支。
func TestPERPage0004OpeningSingle(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	q := openingRequest60("rule-HISTORY", pairOpening60(t, x))
	out := x.reader.call(t, openingPath60+"preview", q, 200)
	require.Equal(t, float64(1), out["total"])
	require.Equal(t, float64(1), out["eligible"])
	require.Len(t, out["eligibleRows"], 1)
	// 第二行不能单独受理。
	q["firstRow"], q["snapshot"] = 3, out["snapshot"]
	x.reader.call(t, openingPath60+"submit", q, 409)
	q["firstRow"] = out["eligibleRows"].([]any)[0]
	sent := x.reader.call(t, openingPath60+"submit", q, 200)
	require.Equal(t, "APPLIED", x.checker.call(t, openingPath60+"review", openingCheck60(sent), 200)["state"])
	assertGroup60(t, x)
}

// TestPERPage0004OpeningBank 非法降低经办矩阵的必要下限时整次读取拒绝。
func TestPERPage0004OpeningBank(t *testing.T) {
	x := startFormal0037(t)
	openingGrant60(t, x)
	sent := submitSupplement60(t, x, openingFile60(t, x))
	ask := object{"objectId": "a", "batchKey": sent["snapshot"], "page": 1, "size": 1}
	matrix := per.InitialFieldMatrix()
	matrix["handle"]["bank.number"] = "none"
	(matrixRecord12{4001, "INDEPENDENT", matrix}).save(t, x.approvalEnv)
	x.checker.call(t, openingPath60+"detail", ask, 503)
}
