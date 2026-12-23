// 工资文件签发授权和预览限流通过真实登录与回环 HTTP 验收。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// exportCreatePath 工资文件签发入口的真实路由，不含管理端前缀。
const exportCreatePath = "enterprise-personnel/exports/create"

// previewLimitPerMinute 同一人同一账套每分钟允许的预览次数，同时限定重试提示的上限。
const previewLimitPerMinute = 60

// exportReply 受控请求的状态、限流重试提示和 JSON 正文。
type exportReply struct {
	code  int    // HTTP 状态，传输或契约失败时为 0
	retry string // Retry-After 响应头原文
	body  object // 受控 JSON 正文
}

// TestPERExportCreateDenied 仅有名册查看权可以预览，但不能签发工资文件。
func TestPERExportCreateDenied(t *testing.T) {
	a, spec := livePayrollRoster(t)
	q := payrollQuery(spec)
	// 先验证只有 per.roster 查看权也能预览，快照取自这次真实预览。
	reply := payrollPreview(t, a.reader, q, 200)
	snapshot, ok := reply["snapshot"].(string)
	if !ok || snapshot == "" {
		t.Fatal("预览未签发真实快照")
	}
	srv := httptest.NewServer(a.reader.http)
	defer srv.Close()
	// 工资文件下载待有真实文件后单独覆盖，此处不伪造受理回执。
	code, out := personnelPost(srv, a.reader.token, exportCreatePath, exportCreateBody(q, snapshot))
	if code != 403 {
		t.Fatalf("无签发权的导出期望 403 实际 %d 原因 %v", code, out["reason"])
	}
}

// exportCreateBody 以独立随机的请求号组装工资签发请求，原查询附带预览签发的真实快照。
func exportCreateBody(q object, snapshot any) object {
	payroll := object{}
	maps.Copy(payroll, q)
	// 快照只能来自真实预览，不得由测试编造。
	payroll["snapshot"] = snapshot
	return object{"requestId": rand.Text(), "kind": "PAYROLL", "payroll": payroll}
}

// TestPERExportPreviewLimit 同人同账套每分钟第 61 次预览须限流，更换查询意图也不能规避。
func TestPERExportPreviewLimit(t *testing.T) {
	a, spec := livePayrollRoster(t)
	srv := httptest.NewServer(a.reader.http)
	defer srv.Close()
	// 三种意图轮换发满一分钟额度，证明限流前每种意图都获准且合并计数。
	intents := exportPreviewIntents(t, spec)
	requireExportPreviewBurst(t, srv, a.reader.token, intents)
	// 第 61 次起任意意图均须 429 并反馈重试时间；不等待，也不借用他人会话。
	for _, q := range intents {
		requireExportLimited(t, exportPost(srv, a.reader.token, payrollPreviewPath, q))
	}
}

// exportPreviewIntents 给出同一人同一账套下三种互不相同的预览查询意图。
func exportPreviewIntents(t *testing.T, spec object) []object {
	// 空工资组改变筛选并放大页大小，与入职月和次月两种工资月意图并列。
	other := payrollQuery(spec)
	other["payGroup"], other["size"] = "other", 50
	return []object{payrollQuery(spec), payrollNextMonthQuery(t, spec), other}
}

// requireExportPreviewBurst 轮换各意图连续预览满一分钟额度，每次都必须成功。
func requireExportPreviewBurst(t *testing.T, srv *httptest.Server, token string, intents []object) {
	t.Helper()
	for i := range previewLimitPerMinute {
		// 轮换意图，计数须按人和账套而非按查询内容。
		got := exportPost(srv, token, payrollPreviewPath, intents[i%len(intents)])
		if got.code != 200 {
			t.Fatalf("限流前第 %d 次预览失败，状态 %d 原因 %v", i+1, got.code, got.body["reason"])
		}
	}
}

// requireExportLimited 限流响应须为 429，并带一分钟额度以内的正整数重试秒数。
func requireExportLimited(t *testing.T, got exportReply) {
	t.Helper()
	if got.code != 429 {
		t.Fatalf("超过额度的预览期望 429 实际 %d 原因 %v", got.code, got.body["reason"])
	}
	// 只要求重试提示落在额度窗口内，不依赖墙钟分钟切换的具体取值。
	seconds, err := strconv.Atoi(got.retry)
	if err != nil || seconds < 1 || seconds > previewLimitPerMinute {
		t.Fatal("限流未反馈一分钟以内的重试时间", strconv.Quote(got.retry))
	}
}

// exportPost 使用真实回环连接发送受控 JSON，并带回限流重试头。
func exportPost(s *httptest.Server, token, path string, q object) exportReply {
	r, err := exportRequest(s.URL, token, path, q)
	if err != nil {
		return exportReply{}
	}
	resp, err := s.Client().Do(r)
	if err != nil {
		return exportReply{}
	}
	// 重试头须在正文被受控解码关闭前读取。
	retry := resp.Header.Get("Retry-After")
	code, out := draftResponse(resp)
	return exportReply{code, retry, out}
}

// exportRequest 按管理端前缀组装携带当前登录凭据的 JSON 请求。
func exportRequest(url, token, path string, q object) (*http.Request, error) {
	data, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequest("POST", url+"/admin/v1/"+path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	// 不能复用管理员会话。
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	return r, nil
}
