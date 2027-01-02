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
	actions := registeredActions18()
	checkActions18(t, prefix, actions)
	// 手工发单和误开专号纠错各有固定动作，未登记的相似路径仍只记通用名称。
	checkActions18(t, "/admin/v1/enterprise-personnel/drafts/", map[string]string{
		"issue": "IssuePersonnelEntry", "issue/synthetic-hidden": "PERSONNEL",
		"ownership": "HandleEntryOwnership", "ownership/synthetic-hidden": "PERSONNEL",
	})
}

// registeredActions18 以实际生成服务逐项核对。
func registeredActions18() map[string]string {
	return map[string]string{"fields/stewards/read": "ReadStewards", "fields/stewards/set": "SetStewards",
		"fields/read": "ReadFieldMatrix", "fields/preview": "PreviewFieldMatrix", "fields/save": "SaveFieldMatrix",
		"fields/history": "FieldHistory", "fields/notices": "FieldNotices", "daily/list": "ListDaily",
		"daily/detail":     "DetailDaily",
		"daily/reveal":     "RevealDaily",
		"daily/export":     "ExportDaily",
		"intake/template":  "TemplateIntake",
		"intake/begin":     "BeginIntake",
		"intake/part":      "PartIntake",
		"intake/preview":   "PreviewIntake",
		"intake/confirm":   "ConfirmIntake",
		"opening/template": "TemplateOpening", "opening/list": "ListOpening", "opening/detail": "DetailOpening",
		"legacy/receipt": "ReadLegacyReceipt", "opening/preview": "PreviewOpening", "opening/submit": "SubmitOpening", "opening/review": "ReviewOpening", "legacy/synthetic-hidden": "PERSONNEL"}
}

// checkActions18 未登记名称必须保持受控。
func checkActions18(t *testing.T, prefix string, actions map[string]string) {
	t.Helper()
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
