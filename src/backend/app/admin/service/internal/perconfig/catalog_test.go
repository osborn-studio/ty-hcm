// 部署目录核对按代码导出的全部人事动作逐项检查，不新增第二份动作清单。
package perconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// catalogItems 根据代码动作生成测试目录项。
func catalogItems(actions []string) []scopecatalog.Item {
	objects := []scopecatalog.Object{{ID: "a", Name: "一店", Kind: "STORE", Key: "1001"}}
	items := make([]scopecatalog.Item, 0, len(actions))
	for _, action := range actions {
		items = append(items, scopecatalog.Item{ID: "per." + action, Name: action, Resource: "personnel", Action: action, Objects: objects})
	}
	return items
}

// writeScopeCatalog 写入测试部署目录文件。
func writeScopeCatalog(t *testing.T, cats []scopecatalog.Catalog) {
	t.Helper()
	raw, err := json.Marshal(cats)
	if err != nil {
		t.Fatal(err)
	}
	writeCatalogFile(t, raw)
}

// writeCatalogFile 把目录原文放进本测试的临时目录，并设为当前部署目录。
func writeCatalogFile(t *testing.T, raw []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", path)
}

// TestPERConfigCatalogComplete 代码里每个人事动作在部署目录中都有对应项时为通过。
func TestPERConfigCatalogComplete(t *testing.T) {
	actions := per.PersonnelActionNames()
	writeScopeCatalog(t, []scopecatalog.Catalog{{TenantID: 7, BookID: "11", Version: "v1", Items: catalogItems(actions)}})
	report, err := CheckCatalog()
	if err != nil || !report.OK || len(report.Missing) != 0 {
		t.Fatalf("完整目录被误判：%+v %v", report, err)
	}
}

// TestPERConfigCatalogMissing 缺一个动作必须定位到具体企业、账套和动作。
func TestPERConfigCatalogMissing(t *testing.T) {
	actions := per.PersonnelActionNames()
	writeScopeCatalog(t, []scopecatalog.Catalog{{TenantID: 7, BookID: "11", Version: "v1", Items: catalogItems(actions[1:])}})
	report, err := CheckCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if report.OK || len(report.Missing) != 1 || report.Missing[0].Action != actions[0] || report.Missing[0].TenantID != 7 || report.Missing[0].BookID != "11" {
		t.Fatalf("缺项未精确定位：%+v", report)
	}
}

// TestPERConfigCatalogEmpty rejects 空目录和缺失文件，不能当作已备齐。
func TestPERConfigCatalogEmpty(t *testing.T) {
	actions := per.PersonnelActionNames()
	writeScopeCatalog(t, []scopecatalog.Catalog{{TenantID: 7, BookID: "11", Version: "v1", Items: []scopecatalog.Item{}}})
	if report, err := CheckCatalog(); err != nil || report.OK || len(report.Missing) != len(actions) {
		t.Fatalf("空目录未逐项报缺：%+v %v", report, err)
	}
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", filepath.Join(t.TempDir(), "missing.json"))
	if report, err := CheckCatalog(); err == nil || report != nil {
		t.Fatal("目录文件缺失仍通过")
	}
}
