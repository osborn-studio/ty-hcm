// 经实际登录的 HTTP 请求核对入口能力。仅在指定 GET 添加协商头。
package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// entryGet 核完整路径和多值请求头，响应仅在内存解析。
func entryGet(t *testing.T, f *fixture, path string, versions ...string) (object, int) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/admin/v1/"+path, nil)
	req.Header.Set("Authorization", "Bearer "+f.token)
	// 刻意保留重复声明，不能默认采用第一项。
	for _, version := range versions {
		req.Header.Add("X-Hcm-Personnel-Entry", version)
	}
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	var got object
	ensure(t, json.Unmarshal(out.Body.Bytes(), &got))
	if out.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("响应允许缓存")
	}
	return got, out.Code
}

// entryUser 仅保留选账资格与一项已核准名册来源。
func entryUser(t *testing.T, f *fixture) *fixture {
	t.Helper()
	id, login := bindEditor(t, f)
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	perDirect(t, f, id, "roster")
	return perLoginHTTP(t, f, login)
}

// TestPEREntryCapabilitiesVersion 真实 GET 和原通用能力在同一登录态对照。
func TestPEREntryCapabilitiesVersion(t *testing.T) {
	f := entryUser(t, perFixture(t))
	for _, headers := range [][]string{nil, {"2"}, {"1", "1"}, {"1,2"}} {
		out, code := entryGet(t, f, perCapabilitiesPath, headers...)
		if code != 200 {
			t.Fatalf("旧版状态 %d", code)
		}
		checkPERProjection(t, out, "roster")
	}
	// 版本头无权绕过原空请求校验。
	if _, code := entryGet(t, f, perCapabilitiesPath+"?actor=foreign", "1"); code != 400 {
		t.Errorf("参数覆盖返回 %d", code)
	}
	out, code := entryGet(t, f, perCapabilitiesPath, "1")
	if code != 200 || sizeOf(out["rosterEntries"]) != 1 {
		t.Fatalf("新版未给名册专用项，状态 %d", code)
	}
}

// entryGroup 仅名册授权限定工资组，选账与其他动作保持独立。
func entryGroup(items []object) []object {
	for _, it := range items {
		if it["id"] == "per.roster" {
			it["objects"] = []object{{"id": "a", "kind": "STORE", "name": "一店", "key": "S1", "group": "pay1"}}
		}
	}
	return items
}

// TestPEREntryCapabilitiesRestricted 旧客户端不扩大识别范围，新版受限授权仅能给出专用条目。
func TestPEREntryCapabilitiesRestricted(t *testing.T) {
	f := entryUser(t, personnelFixture(t, entryGroup))
	if _, code := entryGet(t, f, perCapabilitiesPath); code != 403 {
		t.Fatalf("旧版受限能力返回 %d", code)
	}
	out, code := entryGet(t, f, perCapabilitiesPath, "1")
	// 受限范围不应重复发布到通用能力。
	if code != 200 || sizeOf(out["items"]) != 0 || sizeOf(out["rosterEntries"]) != 1 {
		t.Fatalf("受限专用项应可用且通用项为空，状态 %d", code)
	}
	row := out["rosterEntries"].([]any)[0].(object)
	if row["groupRestricted"] != true || len(row) != 4 {
		t.Fatal("受限标志或最小字段不符")
	}
}

// TestPEREntryCapabilitiesPresence 通过原始 JSON 验证 false 与缺失可区分。
func TestPEREntryCapabilitiesPresence(t *testing.T) {
	f := entryUser(t, perFixture(t))
	out, code := entryGet(t, f, perCapabilitiesPath, "1")
	if code != 200 || sizeOf(out["rosterEntries"]) != 1 {
		t.Fatal("缺入口")
	}
	row := out["rosterEntries"].([]any)[0].(object)
	// 只允许四项，明确拒绝组名或原始授权。
	if len(row) != 4 || row["action"] != "roster" || row["objectId"] != "a" || row["groupRestricted"] != false {
		t.Fatal("字段或显式全店标志不符")
	}
	end, err := time.Parse(time.RFC3339Nano, row["until"].(string))
	ensure(t, err)
	if !end.After(time.Now()) || end.Location() != time.UTC {
		t.Fatal("截止未按 UTC 发布")
	}
}

// TestPEREntryCapabilitiesExpiry 通过真实授权和数据库时钟观察两份来源先后退出。
func TestPEREntryCapabilitiesExpiry(t *testing.T) {
	f := perFixture(t)
	id, login := bindEditor(t, f)
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	staff := perLoginHTTP(t, f, login)
	// 不改系统时钟，以两个短期限核验同一会话。
	first := time.Now().UTC().Add(9 * time.Second).Truncate(time.Second)
	last := first.Add(5 * time.Second)
	for j, end := range []time.Time{first, last} {
		q := directRequest(t, f, id, "GRANT")
		q["itemId"], q["objectId"], q["until"] = "per.roster", []string{"a", "b"}[j], end.Format(time.RFC3339)
		directCommit(t, f, q)
	}
	requireEntries(t, staff, "ab")
	time.Sleep(time.Until(first.Add(25 * time.Millisecond)))
	requireEntries(t, staff, "b")
	time.Sleep(time.Until(last.Add(25 * time.Millisecond)))
	if _, code := entryGet(t, staff, perCapabilitiesPath, "1"); code != 403 {
		t.Fatalf("授权全部截止后状态 %d", code)
	}
}

// requireEntries 检查每次 GET 返回的完整集合。
func requireEntries(t *testing.T, f *fixture, want string) {
	t.Helper()
	out, code := entryGet(t, f, perCapabilitiesPath, "1")
	if code != 200 || sizeOf(out["rosterEntries"]) != len(want) {
		t.Fatalf("期望 %s，状态 %d，项数 %d", want, code, sizeOf(out["rosterEntries"]))
	}
	// 只核公开叶标识，不输出授权原文。
	for j, row := range out["rosterEntries"].([]any) {
		if row.(object)["objectId"] != string(want[j]) {
			t.Fatal("错误门店")
		}
	}
}
