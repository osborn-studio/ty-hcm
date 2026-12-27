// P11 同一人第二份雇佣的原单、当前计数和已下载文件都要受重新查阅资格约束。
package server_test

import (
	"net/http/httptest"
	"testing"
)

// secondCatalog62 同一份合成角色同时拥有原单出处、名册和签发资格。
func secondCatalog62(items []object) []object {
	rows := rosterExportItems(items)
	for _, item := range rows {
		if item["id"] == "per.roster" {
			item["profile"].(object)["fields"].(object)["origin"] = []string{"read"}
		}
	}
	return rows
}

// secondRoster62 先完成两份真实入职，再按第二份雇佣定位原单。
func secondRoster62(t *testing.T, a *approvalEnv) object {
	t.Helper()
	spec := onboardFixture(t, a)
	first := executionReady(t, a)
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(first, "DISPATCH"))
	verifyOnboard(t, a)
	secondOrigin(t, a, "co2")
	spec["company"], spec["sourceKey"], spec["payor"], spec["legal"] = "co2", "row-b", "co2", "co2"
	second := freeReady(t, a, spec, "unit2")
	approvalConfirm(t, a.reader, entryAction(second, "DISPATCH"))
	// 仍用同一业务日的公司筛选和雇佣粒度返回原列表。
	q := object{"day": spec["arrivalDate"], "grain": "EMPLOYMENT", "company": "co2"}
	page := rosterQuery(t, a.reader, q)
	q["snapshot"] = page["snapshot"]
	target := object{"query": q, "key": oneRoster(t, page)["key"]}
	row := oneRoster(t, a.reader.call(t, rosterPath+"detail", target, 200))
	if row["company"] != "co2" || row["caseId"] != second["caseId"] || oneRoster(t, rosterQuery(t, a.reader, q))["key"] != target["key"] {
		t.Fatal("第二雇佣原单或返回页错误")
	}
	return target
}

// TestPER0062RevokeSecond 只撤名册，不撤下载和签发，旧快照及历史下载同时失效。
func TestPER0062RevokeSecond(t *testing.T) {
	a := approvalAt(t, secondCatalog62, "4001")
	id := rosterExportReaderID(t, a)
	grant := perDirect(t, a.fixture, id, "roster")
	perDirect(t, a.fixture, id, "export")
	perDirect(t, a.fixture, id, "export_download")
	target := secondRoster62(t, a)
	q := target["query"].(object)
	srv := httptest.NewServer(a.reader.http)
	defer srv.Close()
	created := rosterExportCreate(t, srv, a.reader.token, q)
	rosterExportDownload(t, srv, a.reader.token, created)
	// 保留下载许可和完整下载凭证，单独撤掉原查阅范围。
	revokeEntry(t, a.fixture, id, grant)
	denyRoster(t, a.reader, q)
	a.reader.call(t, rosterPath+"detail", target, 403)
	out := exportPost(srv, a.reader.token, rosterExportDownloadPath, rosterExportDownloadBody(created))
	if out.code != 403 || out.body["content"] != nil {
		t.Fatal("撤权后仍能读取历史文件", out.code)
	}
}
