// 核对号码域、历史边界和真实传输结果，不复用真实人员信息。
package server_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	// 共用平台的事务和身份模型。
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/pkg/entgo/viewer"
)

// oldStaff 两家公司在相交期间都使用文本工号 0007。
func (m *matchEnv) oldStaff(t *testing.T, p *ent.HcmPerPerson, company string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	m.db.Client.HcmPerIdentifier.Create().SetTenantID(p.TenantID).SetOriginBookID(p.OriginBookID).SetRevisionID(p.RevisionID).
		SetPersonID(p.ID).SetKind("STAFF").SetNamespace(company).SetSourceKey("old").SetValueKey("0007").
		SetProofRef("history").SetValidFrom(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)).
		SetValidUntil(time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)).SaveX(ctx)
}

// matchOverHTTP 在随机端口读取查重响应，不记录请求及凭据。
func (m *matchEnv) matchOverHTTP(t *testing.T, key string) object {
	t.Helper()
	server := httptest.NewServer(m.reader.http)
	defer server.Close()
	q := matchRequest()
	q["sourceKey"] = key
	raw, err := json.Marshal(q)
	ensure(t, err)
	req, err := http.NewRequestWithContext(t.Context(), "POST", server.URL+"/admin/v1/"+perMatchPath, bytes.NewReader(raw))
	ensure(t, err)
	req.Header.Set("Authorization", "Bearer "+m.reader.token)
	req.Header.Set("Content-Type", "application/json")
	// 从回环网络实际发出请求。
	resp, err := server.Client().Do(req)
	ensure(t, err)
	defer cleanup.Finish(resp.Body.Close)
	return readMatchResponse(t, resp)
}

// readMatchResponse 成功结果不得由中间缓存留存。
func readMatchResponse(t *testing.T, resp *http.Response) object {
	t.Helper()
	if resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("传输状态或缓存策略不符")
	}
	var out object
	ensure(t, json.NewDecoder(resp.Body).Decode(&out))
	return out
}

// TestPERMatchHistory 旧号必须核对原公司和日期，不能单凭工号认领。
func TestPERMatchHistory(t *testing.T) {
	m := newMatchEnv(t)
	m.matchRule(t)
	m.oldStaff(t, m.matchPerson(t, m.book.ID, "P0007", "a"), "co1")
	m.oldStaff(t, m.matchPerson(t, m.book.ID, "P0008", "b"), "co2")
	row := sourceRow()
	row["name"], row["staffNo"], row["observed"] = "不同姓名", "0007", "2020-12-31"
	// 不同域指向不同人，返回的候选也必须不同。
	m.checkOldStaff(t, row, "co1", "***07")
	m.checkOldStaff(t, row, "co2", "***08")
	row["observed"] = "2021-01-01"
	m.approve(t, "expired", row)
	if m.matchOverHTTP(t, "expired")["outcome"] != "NONE" {
		t.Fatal("首个失效日仍然命中")
	}
}

// checkOldStaff 校验一份弱证据只出现一个脱敏候选。
func (m *matchEnv) checkOldStaff(t *testing.T, row object, company, no string) {
	t.Helper()
	row["originalCompany"] = company
	m.approve(t, company, row)
	out := m.matchOverHTTP(t, company)
	list, _ := out["candidates"].(object)
	items, _ := list["items"].([]any)
	if out["outcome"] != "CANDIDATES" || len(items) != 1 || items[0].(object)["maskedNumber"] != no || items[0].(object)["basis"] != "STAFF" {
		t.Fatal("跨公司串号或单凭工号认领")
	}
}
