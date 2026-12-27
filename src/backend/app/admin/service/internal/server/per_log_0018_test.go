// 增量方法有独立的受控日志动作，不能把路由或输入拼到动作名。
package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestPER0018RegisteredActions 按实际路径记录固定名字，伪造路径和用户输入不会出现在日志中。
func TestPER0018RegisteredActions(t *testing.T) {
	const prefix = "/admin/v1/enterprise-personnel-"
	actions := map[string]string{"fields/stewards/read": "ReadStewards", "fields/stewards/set": "SetStewards",
		"fields/read": "ReadFieldMatrix", "fields/preview": "PreviewFieldMatrix", "fields/save": "SaveFieldMatrix",
		"fields/history": "FieldHistory", "fields/notices": "FieldNotices", "legacy/receipt": "ReadLegacyReceipt", "opening/preview": "PreviewOpening", "opening/submit": "SubmitOpening", "opening/review": "ReviewOpening", "legacy/synthetic-hidden": "PERSONNEL"}
	for path, want := range actions {
		t.Run(want, func(t *testing.T) {
			buf := capturePersonnelLog(t)
			req := httptest.NewRequest("POST", prefix+path+"?s=synthetic-param", strings.NewReader("synthetic-body"))
			// 只允许固定注册路径映射到受控动作名。
			if !isPersonnelHTTP(req) || personnelAction(req) != want {
				t.Fatal("未识别受控动作")
			}
			servePersonnelHTTP(httptest.NewRecorder(), req, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(403) }))
			if !strings.Contains(buf.String(), `"action":"`+want+`"`) {
				t.Fatal("动作未列入允许范围")
			}
			checkFinalEvent(t, buf, 403, "REFUSED")
		})
	}
}
