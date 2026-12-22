// 受控授权目录测试只使用临时目录和合成 JSON。
package scopecatalog

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// validCatalogJSON 包含两个企业和两个账套，用于验证严格隔离。
const validCatalogJSON = `[
{"tenantId":10,"bookId":"11","version":"v1","managers":[{"userId":7,"personKey":"person-7"},{"userId":8,"personKey":"person-8"}],
"items":[{"id":"schedule.view","name":"查询排班","resource":"schedule","action":"view","objects":[
{"id":"store-east","name":"东店","kind":"STORE","key":"store-1","group":"day"},
{"id":"self","name":"本人","kind":"SELF","key":"SELF"}]}]},
{"tenantId":10,"bookId":"12","version":"other-book","managers":[{"userId":70,"personKey":"other-book-user"}],"items":[]},
{"tenantId":20,"bookId":"11","version":"other-tenant","managers":[{"userId":70,"personKey":"other-tenant-user"}],"items":[]}
]`

// writeCatalog 将一份合成目录写入当前测试独有的临时文件。
func writeCatalog(t *testing.T, data []byte) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", name)
	return name
}

// TestLoadFiltersTenantBookAndManager 核对字段契约、企业账套过滤和人员键查询。
func TestLoadFiltersTenantBookAndManager(t *testing.T) {
	writeCatalog(t, []byte(validCatalogJSON))
	got, err := Load(10, 11)
	expectError(t, err, nil)
	want := expectedCatalog()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("目录过滤或字段映射错误：%+v", got)
	}
	if got.ManagerKey(7) != "person-7" || got.ManagerKey(8) != "person-8" ||
		got.ManagerKey(70) != "" || got.ManagerKey(99) != "" {
		t.Fatalf("管理人键查询越界或缺失：%+v", got.Managers)
	}
}

// expectedCatalog 返回唯一允许读取的企业账套快照。
func expectedCatalog() Catalog {
	return Catalog{TenantID: 10, BookID: "11", Version: "v1",
		Managers: []Manager{{UserID: 7, PersonKey: "person-7"}, {UserID: 8, PersonKey: "person-8"}},
		Items: []Item{{ID: "schedule.view", Name: "查询排班", Resource: "schedule", Action: "view",
			Objects: []Object{{ID: "store-east", Name: "东店", Kind: "STORE", Key: "store-1", Group: "day"},
				{ID: "self", Name: "本人", Kind: "SELF", Key: "SELF"}}}}}
}

// TestLoadMissingConfigurationOrFile 核对未配置和文件不存在均返回空目录。
func TestLoadMissingConfigurationOrFile(t *testing.T) {
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", "")
	got, err := Load(10, 11)
	expectError(t, err, nil)
	if !reflect.DeepEqual(got, Catalog{}) {
		t.Fatalf("未配置时返回了目录：%+v", got)
	}
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", filepath.Join(t.TempDir(), "missing.json"))
	got, err = Load(10, 11)
	expectError(t, err, nil)
	if !reflect.DeepEqual(got, Catalog{}) {
		t.Fatalf("文件不存在时返回了目录：%+v", got)
	}
}

// TestLoadUnknownTenantBook 核对文件内其他企业和账套不会作为结果外泄。
func TestLoadUnknownTenantBook(t *testing.T) {
	writeCatalog(t, []byte(validCatalogJSON))
	got, err := Load(99, 99)
	expectError(t, err, nil)
	if !reflect.DeepEqual(got, Catalog{}) {
		t.Fatalf("未知企业账套返回了数据：%+v", got)
	}
}

// expectError 使用 errors.Is 语义核对目录错误。
func expectError(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("得到错误 %v，预期 %v", err, want)
	}
}
