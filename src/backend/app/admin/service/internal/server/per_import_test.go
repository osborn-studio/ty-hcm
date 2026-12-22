// 用真实选账会话上传原始工作簿并回读受理。
package server_test

import (
	"encoding/base64"
	"go-wind-admin/app/admin/service/internal/perfile"
	"testing"
)

const importPath = "enterprise-personnel/imports/"

// importCatalog 预检和错误报告接收为两种独立资格。
func importCatalog(items []object) []object {
	for _, action := range []string{"import", "import_download"} {
		access := "write"
		if action == "import_download" {
			access = "read"
		}
		profile := object{"fields": object{"file": []string{access}}, "states": []string{"STATELESS"}}
		items = append(items, object{"id": "per." + action, "resource": "personnel", "action": action, "name": "文件" + action, "objects": items[0]["objects"], "profile": profile})
	}
	return items
}

// importSession 测试只向合成办理人授权单店。
func importSession(t *testing.T) *fixture {
	t.Helper()
	f := personnelFixture(t, importCatalog)
	id, login := bindEditor(t, f)
	perDirect(t, f, id, "import")
	perDirect(t, f, id, "import_download")
	a := *f
	a.login = login
	a.token = ""
	a.token = a.call(t, "login", login, 200)["access_token"].(string)
	return &a
}

// TestPERImportCheckTemplate 原始下载内容应为可解析的版本化模板。
func TestPERImportCheckTemplate(t *testing.T) {
	f := importSession(t)
	q := object{"objectId": "a", "tab": "人员", "format": "xlsx"}
	file := f.call(t, importPath+"template", q, 200)
	raw, err := base64.StdEncoding.DecodeString(file["content"].(string))
	ensure(t, err)
	sheets, err := perfile.ReadWorkbook(raw)
	ensure(t, err)
	if file["version"] != perfile.Version || sheets[0].Name != "人员" {
		t.Fatal("模板失配")
	}
	q["objectId"] = "b"
	f.call(t, importPath+"template", q, 403)
}
