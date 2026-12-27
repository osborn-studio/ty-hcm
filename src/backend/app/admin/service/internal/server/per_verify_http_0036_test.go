// 代录正式入口从 HTTP 完成切换、保存、重放和版本核对，不手插代录记录。
package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
)

// verifyHTTPPath0036 代录与核验的正式服务前缀。
const verifyHTTPPath0036 = "/admin/v1/enterprise-personnel-verify/"

// verifyTarget0036 从实际原单生成页面版本，编号全部使用十进制字符串。
func verifyTarget0036(version, epoch, revision, caseID int64) object {
	return object{"caseId": fmt.Sprint(caseID), "revisionId": fmt.Sprint(revision), "version": fmt.Sprint(version), "fillEpoch": fmt.Sprint(epoch)}
}

// callVerify0036 失败时保留实际状态和响应体，便于定位正式入口错误。
func callVerify0036(t *testing.T, x *formal0037, action string, input object, want int) object {
	t.Helper()
	return callVerifyFixture0036(t, x.reader, action, input, want)
}

// callVerifyFixture0036 复用不同正式夹具的当前登录人。
func callVerifyFixture0036(t *testing.T, f *fixture, action string, input object, want int) object {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/enterprise-personnel-verify/"+action, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	if out.Code != want {
		t.Fatalf("%s 期望 %d，实际 %d：%s", action, want, out.Code, out.Body.String())
	}
	var got object
	if err = json.Unmarshal(out.Body.Bytes(), &got); err != nil {
		t.Fatalf("%s 响应无法解析：%v，正文 %q", action, err, out.Body.String())
	}
	return got
}

// TestPER0036ProxyHTTP 切换原因不可改，代录保存保留代录人并由统一命令回读。
func TestPER0036ProxyHTTP(t *testing.T) {
	x := startFormal0037(t)
	doc := x.register0037(t)
	target := verifyTarget0036(doc.Version, doc.FillEpoch, doc.RevisionID, doc.CaseID)
	switchRequest := object{"target": target, "requestId": "proxy-switch-http", "proxy": true, "reason": object{"kind": "NO_COMPUTER"}}
	callVerify0036(t, x, "proxy/switch", switchRequest, 200)
	doc = x.db.Client.HcmPerDocket.GetX(x.ctx, doc.ID)
	if doc.FillMode != "PROXY" || doc.WriterRef == nil {
		t.Fatal("代录切换未生效")
	}
	var content struct {
		Reason  int64  `json:"reason,string"`
		ProxyBy int64  `json:"proxyBy,string"`
		ProxyAt string `json:"proxyAt"`
	}
	if err := json.Unmarshal(doc.Form, &content); err != nil {
		t.Fatal(err)
	}
	if content.Reason <= 0 || content.ProxyBy != doc.OwnerBindingID || content.ProxyAt == "" {
		t.Fatal("代录原因、代录人或时间缺失")
	}
	saveRequest := object{"target": verifyTarget0036(doc.Version, doc.FillEpoch, doc.RevisionID, doc.CaseID), "requestId": "proxy-save-http",
		"updateMask": []string{"name"}, "values": object{"name": "合成代录姓名"}}
	callVerify0036(t, x, "proxy/save", saveRequest, 200)
	before := x.db.Client.HcmCommand.Query().Where(hcmcommand.RequestKey("proxy-save-http")).CountX(x.ctx)
	callVerify0036(t, x, "proxy/save", saveRequest, 200)
	after := x.db.Client.HcmCommand.Query().Where(hcmcommand.RequestKey("proxy-save-http")).CountX(x.ctx)
	if before != 1 || after != before {
		t.Fatal("同一请求被重复办理")
	}
	saveRequest["values"] = object{"name": "另一姓名"}
	callVerify0036(t, x, "proxy/save", saveRequest, 409)
}
