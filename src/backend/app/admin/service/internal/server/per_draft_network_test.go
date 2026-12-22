// 从真实回环连接检查两个窗口竞争和不同经办人的材料隔离。
package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	// 共用安全关闭与隔离库身份。
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/pkg/entgo/viewer"
)

// draftPost 使用当前登录的凭据，响应不得进入共享缓存。
func draftPost(s *httptest.Server, token, path string, q object) (int, object) {
	return personnelPost(s, token, draftPath+path, q)
}

// personnelPost 使用真实回环连接，路由由各场景独立固定。
func personnelPost(s *httptest.Server, token, path string, q object) (int, object) {
	data, err := json.Marshal(q)
	if err != nil {
		return 0, nil
	}
	r, err := http.NewRequest("POST", s.URL+"/admin/v1/"+path, bytes.NewReader(data))
	if err != nil {
		return 0, nil
	}
	// 不能复用管理员会话。
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	resp, err := s.Client().Do(r)
	if err != nil {
		return 0, nil
	}
	return draftResponse(resp)
}

// draftResponse 解码受控业务结果。
func draftResponse(resp *http.Response) (int, object) {
	defer cleanup.Finish(resp.Body.Close)
	// 只在测试内解析，任何失败均不输出请求原文。
	raw, err := io.ReadAll(resp.Body)
	var out object
	if err != nil || resp.Header.Get("Cache-Control") != "no-store" || json.Unmarshal(raw, &out) != nil {
		return 0, nil
	}
	return resp.StatusCode, out
}

// TestPERDraftRace 两个真实请求基于同一旧版并发保存，只能成功一笔。
func TestPERDraftRace(t *testing.T) {
	m := draftEnv(t)
	srv := httptest.NewServer(m.reader.http)
	defer srv.Close()
	status, got := draftPost(srv, m.reader.token, "create", draftCreate())
	if status != 200 {
		t.Fatal(status)
	}
	// 同一窗口原始值分别提交两次独立保存。
	codes := sendRacingSaves(srv, m.reader.token, got)
	if !slices.Equal(codes, []int{200, 409}) {
		t.Fatal(codes)
	}
	checkDraftRace(t, m, got)
}

// sendRacingSaves 使用同一成员的两个并发请求。
func sendRacingSaves(srv *httptest.Server, token string, got object) []int {
	gate := make(chan struct{})
	result := make(chan int, 2)
	for _, no := range []string{"0007", "0008"} {
		q := draftSave(got, "staffNo", no)
		go func() { <-gate; code, _ := draftPost(srv, token, "save", q); result <- code }()
	}
	// 同时释放两个独立连接，检查最终修订和审计。
	close(gate)
	codes := []int{<-result, <-result}
	slices.Sort(codes)
	return codes
}

// checkDraftRace 只保留获胜者及一条版本变化。
func checkDraftRace(t *testing.T, m *matchEnv, got object) {
	t.Helper()
	got["version"] = "2"
	reply := m.reader.call(t, draftPath+"read", draftTarget(got), 200)
	key := reply["data"].(object)["staffNo"]
	if key != "0007" && key != "0008" {
		t.Fatal("保存结果不属于这两个请求")
	}
	// 直接核对最终数据库行版本。
	db := m.db.Client
	row := db.HcmRevision.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if row.Version != 2 || reply["segmentNo"] != got["segmentNo"] {
		t.Fatal("重复推进版本或覆盖段号")
	}
}

// otherDraftEditor 独立自然人，具有同一门店的入职和材料原件权限。
func otherDraftEditor(t *testing.T, m *matchEnv) *fixture {
	t.Helper()
	in := editorInput(t, m.fixture)
	data := in["directory"].(object)["data"].(object)
	data["username"], in["personKey"] = "second_draft_editor", "m2"
	m.call(t, editorPath+"/preview", in, 200)
	id := m.call(t, editorPath+"/apply", in, 200)["id"]
	perDirect(t, m.fixture, id, "entry")
	perDirect(t, m.fixture, id, "download")
	return perLoginHTTP(t, m.fixture, object{"username": data["username"], "password": data["password"], "grant_type": "password"})
}

// TestPERDraftOtherOwner 即使同店同权，其他成员也不可读本人草稿或取件。
func TestPERDraftOtherOwner(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	m := draftPermissions(t, false, "upload", "download")
	other := otherDraftEditor(t, m)
	saved := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	srv := httptest.NewServer(m.http)
	defer srv.Close()
	raw := draftImage(t)
	code, out := draftPost(srv, m.reader.token, "upload", draftFile(saved, raw))
	if code != 200 {
		t.Fatal(code)
	}
	// 验证他人拥有同一入口权限，仍不能借用成单后的引用。
	other.call(t, draftPath+"create", draftCreate(), 200)
	other.call(t, draftPath+"read", draftTarget(out), 404)
	draftDownloadCheck{srv, m, other}.verifyPrivateDownload(t, out, raw)
}

// draftDownloadCheck 独立登录的本人与另一位获权经办人。
type draftDownloadCheck struct {
	server *httptest.Server // 本机回环连接
	owner  *matchEnv        // 原经办人
	second *fixture         // 另一经办人
}

// verifyPrivateDownload 同一材料授权请求用两个不同账号实际发送。
func (d draftDownloadCheck) verifyPrivateDownload(t *testing.T, out object, raw []byte) {
	srv, m, other := d.server, d.owner, d.second
	t.Helper()
	q := object{"target": draftTarget(out), "material": out["materials"].([]any)[0]}
	code, got := draftPost(srv, m.reader.token, "download", q)
	if code != 200 || got["content"] != draftFile(out, raw)["content"] {
		t.Fatal("原人实际下载失败", code)
	}
	code, got = draftPost(srv, other.token, "download", q)
	if code != 404 || got["content"] != nil {
		t.Fatal("跨人下载", code)
	}
	// 错来源、错版本也不能沿用同一材料。
	q["target"].(object)["sourceKey"] = "unapproved"
	m.reader.call(t, draftPath+"download", q, 404)
	q["target"].(object)["sourceKey"] = "row-a"
	q["target"].(object)["sourceVersion"] = "2"
	m.reader.call(t, draftPath+"download", q, 409)
}

// TestPERDraftRefresh 原经办人按旧版本回读最新值，但预览和写入仍校验旧版。
func TestPERDraftRefresh(t *testing.T) {
	m := draftEnv(t)
	saved := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	m.reader.call(t, draftPath+"save", draftSave(saved, "staffNo", "0007"), 200)
	m.reader.call(t, draftPath+"save", draftSave(saved, "staffNo", "0008"), 409)
	q := draftTarget(saved)
	latest := m.reader.call(t, draftPath+"read", q, 200)
	if latest["version"] != "2" || latest["data"].(object)["staffNo"] != "0007" {
		t.Fatal("无法比对冲突后的最新可见版本")
	}
	// 不允许跨修订号回读，预览也不能沿用过期版本。
	m.reader.call(t, draftPath+"preview", q, 409)
	q["revisionNo"] = "2"
	m.reader.call(t, draftPath+"read", q, 409)
}
