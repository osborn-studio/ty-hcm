// 真实 HTTP 到达授权或请求形状拦截点后，拒绝报文和运行日志均不得回显内容。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0012InterceptContent 可读无备注权、重复键及嵌套越界都不得回显明文或原始凭据。
func TestPER0012InterceptContent(t *testing.T) {
	a, q, _ := fieldRoster(t, "storeView")
	page := rosterQuery(t, a.checker, q)
	row := oneRoster(t, page)
	q["snapshot"] = page["snapshot"]
	target := object{"query": q, "key": row["key"]}
	// 门店查看人没有备注版号，使用合法首写版本使请求真正到达授权判断。
	if row["version"] != "" {
		t.Fatalf("门店查看人的工作备注版号未留空，实际 %q", row["version"])
	}
	in := object{"target": target, "expectedVersion": "0", "requestId": rand.Text(), "updateMask": "note", "note": per0002BodyMarker}
	raw, err := json.Marshal(in)
	ensure(t, err)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	count := db.HcmCommand.Query().CountX(ctx)
	// 恰好命中三个不同的拦截条件，解析错误要早于业务权限检查。
	requireClosed0012(t, a.checker, raw, 403)
	requireClosed0012(t, a.checker, bytes.Replace(raw, []byte(`"note":`), []byte(`"note":"duplicate","note":`), 1), 400)
	requireClosed0012(t, a.checker, bytes.Replace(raw, []byte(`"query":`), []byte(`"salary":12345,"query":`), 1), 400)
	if db.HcmCommand.Query().CountX(ctx) != count || db.HcmPerPerson.Query().OnlyX(ctx).Version != 1 || db.HcmPerNote.Query().ExistX(ctx) {
		t.Fatal("被拦截请求进入业务受理或推进人员版本")
	}
}

// requireClosed0012 使用严格日志检查和经解析的拒绝体，防止通过编码变体泄露。
func requireClosed0012(t *testing.T, f *fixture, raw []byte, want int) {
	t.Helper()
	var captured bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&captured)
	defer log.SetOutput(previous)
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+rosterPath+"note", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Content-Type", "application/json")
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	if out.Code != want {
		t.Fatalf("拦截应返回 %d，实际 %d", want, out.Code)
	}
	// 同时核验日志结构、原始响应及 JSON 转义还原后的内容。
	per0002NoLeak(t, captured.String(), f.token)
	per0002Sequence(t, per0002Entries(t, captured.String(), want), want)
	closedBody0012(t, out.Body.Bytes(), f.token)
}

// closedBody0012 每个嵌套层都以实际解码后的原文检查合成内容标记。
func closedBody0012(t *testing.T, raw []byte, token string) {
	t.Helper()
	per0002NoLeak(t, string(raw), token)
	var data object
	ensure(t, json.Unmarshal(raw, &data))
	fieldClosed(t, data)
	inspectClosed0012(t, data, token)
}

// inspectClosed0012 跟踪信息、错误详情和数组元素也适用相同的拒漏检查。
func inspectClosed0012(t *testing.T, value any, token string) {
	t.Helper()
	switch v := value.(type) {
	case string:
		per0002NoLeak(t, v, token)
	// 对名称和值分别查验，避免只追踪公开的顶层字段。
	case map[string]any:
		for k, item := range v {
			per0002NoLeak(t, k, token)
			inspectClosed0012(t, item, token)
		}
	case []any:
		for _, item := range v {
			inspectClosed0012(t, item, token)
		}
	}
}
