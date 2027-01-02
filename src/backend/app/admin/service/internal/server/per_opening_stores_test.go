// 多门店名单走正式双签配置与当前逐店授权。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/per"
)

// openingOtherShop 发布二店独立的雇主、岗位、工资和编制。
func openingOtherShop(t *testing.T, x *formal0037, company string) *formalMove7 {
	day, err := time.Parse(time.DateOnly, x.day)
	require.NoError(t, err)
	a := &formalMove7{formal0037: x, entry: day}
	a.transfer7().receivingOrg(t)
	a.grant7(t, x.reader, per.ConfigLoad, "b")
	a.grant7(t, x.checker, per.ConfigConfirm, "b")
	if company == "co2" {
		seedMatrix12(t, x.approvalEnv, company)
	}
	// 核准二店真实组织版本及各项职责。
	publishOpeningShop(t, a, company)
	return a
}

// publishOpeningShop 使用二店独立业务键，不能借用首店审批件。
func publishOpeningShop(t *testing.T, a *formalMove7, company string) {
	db, ctx := a.db.Client, a.ctx
	org := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4002)).OnlyIDX(ctx)
	pos := db.Position.Query().Where(position.Code("post2")).OnlyIDX(ctx)
	publish := openingShopPublisher(t, a, company)
	publish("POST", object{"orgVersionId": org, "positionKey": "post2", "employerKey": company, "departmentId": 4002, "quotaKey": "quota2", "positionId": pos, "locationKey": "S2", "rosterRevision": 1})
	id := db.HcmPerPostVersion.Query().Where(hcmperpostversion.PositionKey("post2")).OnlyIDX(ctx)
	publish("CAPACITY", object{"positionKey": "post2", "postId": id, "quotaKey": "quota2", "rosterRevision": 1, "limit": 2})
	// 不同门店的工资组和启用依据独立。
	duty := dutyBody44(company)
	duty["group"], duty["worksite"] = "pay3", "S2"
	publish("DUTY", duty)
	publish("PAYROLL", object{"group": "pay3", "payor": company, "currency": "CNY", "unit": "MONTH", "responsibilityVersion": 1})
	publish("ENABLE", object{"employerKey": company, "enabledFrom": a.day})
}

// openingShopPublisher 按正式准备与确认流程签发。
func openingShopPublisher(t *testing.T, a *formalMove7, company string) func(string, object) {
	return func(sub string, spec object) {
		d := a.publication11(t, "APPROVAL", sub, spec)
		spec["orgScope"], spec["companyKey"] = []int64{4002}, company
		raw, err := json.Marshal(spec)
		require.NoError(t, err)
		d.Draft.From, d.Draft.Key, d.Draft.Spec = a.day, "other-"+sub, raw
		if sub == "DUTY" {
			d.Draft.Key = "duty-" + company + "-4002"
		}
		a.confirmDraft11(t, a.maker, a.checkerHR, d)
	}
}

// TestPERPage0004OpeningStores 同一人的第二家公司位于二店，授权缺一必须整人隐藏。
func TestPERPage0004OpeningStores(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: moveCatalog7})
	openingGrant60(t, x)
	a := openingOtherShop(t, x, "co2")
	second := openingNameRow60("合成上级", "0009", "00ZK007")
	second[1], second[5], second[6], second[7], second[8], second[10], second[13], second[14] = "13800000001", "co2", "4002", "4002", "post2", "pay3", "000000000001", "2022-06-15"
	q := pageOpeningFile(t, x, second)
	out := x.reader.call(t, openingPath60+"preview", q, 200)
	require.Equal(t, "INVALID", out["state"])
	require.NotContains(t, out["issues"].([]any)[0].(object), "name")
	// 送核后，另一位经办须对两店都有核对权。
	a.grant7(t, x.reader, "enroll_submit", "b")
	sent := submitSupplement60(t, x, q["content"].(string))
	inspectOpeningStores(t, a, sent)
	reviewSupplement60(t, x, sent)
	assertGroup60(t, x)
}

// inspectOpeningStores 同一批次缺店不计数，拿到原组号也不能绕过。
func inspectOpeningStores(t *testing.T, a *formalMove7, sent object) {
	ask := object{"objectId": "a", "page": 1, "size": 20}
	require.Empty(t, a.checker.call(t, openingPath60+"list", ask, 200)["items"])
	ask["batchKey"] = sent["snapshot"]
	a.checker.call(t, openingPath60+"detail", ask, 403)
	check := object{"objectId": "a", "requestId": rand.Text(), "groupId": sent["groupId"], "decision": "PASS", "snapshot": sent["snapshot"]}
	a.checker.call(t, openingPath60+"review", check, 403)
	// 补齐实际核对权限才返回二店岗位。
	a.grant7(t, a.checker, "enroll_check", "b")
	item := a.checker.call(t, openingPath60+"detail", ask, 200)["items"].([]any)[0].(object)
	rows := item["rows"].([]any)
	require.Len(t, rows, 2)
	require.Equal(t, "4002", rows[1].(object)["fields"].(object)["store"])
}

// TestPERPage0004OpeningOtherStore 一家公司两店多人上传，二店人员可独立提交。
func TestPERPage0004OpeningOtherStore(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: moveCatalog7})
	openingGrant60(t, x)
	a := openingOtherShop(t, x, "co1")
	a.grant7(t, x.reader, "enroll_submit", "b")
	second := openingNameRow60("合成二店", "0009", "000077")
	second[6], second[7], second[8], second[10] = "4002", "4002", "post2", "pay3"
	q := pageOpeningFile(t, x, second)
	out := x.reader.call(t, openingPath60+"preview", q, 200)
	require.Equal(t, float64(2), out["eligible"])
	// 首店提交整表，实际二店核对授权独立。
	q["firstRow"], q["snapshot"] = 3, out["snapshot"]
	sent := x.reader.call(t, openingPath60+"submit", q, 200)
	a.grant7(t, x.checker, "enroll_check", "b")
	reviewSupplement60(t, x, sent)
	require.Equal(t, int64(4002), x.db.Client.HcmPerSegment.Query().OnlyX(x.ctx).OrgID)
}

// TestPERPage0004OpeningStoreReplay 旧请求、旧名单均不能绕过二店撤权。
func TestPERPage0004OpeningStoreReplay(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: moveCatalog7})
	openingGrant60(t, x)
	a := openingOtherShop(t, x, "co1")
	a.grant7(t, x.reader, "enroll_submit", "b")
	a.grant7(t, x.checker, "enroll_check", "b")
	second := openingNameRow60("合成上级", "0009", "000077")
	second[6], second[7], second[8], second[10] = "4002", "4002", "post2", "pay3"
	q := pageOpeningFile(t, x, second)
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	// 同批两人分别送核，撤权不影响已授权的另一人。
	q["firstRow"] = 2
	x.reader.call(t, openingPath60+"submit", q, 200)
	q["firstRow"] = 3
	sent := x.reader.call(t, openingPath60+"submit", q, 200)
	checkOpeningRevoke(t, x, sent)
	x.reader.call(t, openingPath60+"submit", q, 403)
}

// checkOpeningRevoke 撤销两人二店的在职名单权限，核对页人数和链接同步更新。
func checkOpeningRevoke(t *testing.T, x *formal0037, sent object) {
	ask := object{"objectId": "a", "page": 1, "size": 20, "batchKey": sent["batchKey"]}
	require.Len(t, x.checker.call(t, openingPath60+"detail", ask, 200)["items"], 2)
	n := x.db.Client.HcmDirectGrant.Update().Where(g.BookID(x.book.ID), g.ObjectID("b"), g.ItemIDIn("per.enroll_submit", "per.enroll_check")).SetRevokedAt(time.Now()).SetRevokedBy(1).SetRevokeReason("二店撤权").AddVersion(1).SaveX(x.ctx)
	require.Equal(t, 2, n)
	// 已拿到原组号时同样重验。
	after := x.checker.call(t, openingPath60+"detail", ask, 200)
	require.Len(t, after["items"], 1)
	require.Equal(t, float64(1), after["total"])
	require.Equal(t, false, after["items"].([]any)[0].(object)["sameName"])
	check := object{"objectId": "a", "requestId": rand.Text(), "groupId": sent["groupId"], "decision": "RETURN", "returnReason": "合成退回", "snapshot": sent["snapshot"]}
	x.checker.call(t, openingPath60+"review", check, 403)
}
