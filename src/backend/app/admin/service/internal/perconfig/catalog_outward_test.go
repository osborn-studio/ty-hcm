// 部署目录补登对外动作名的核对，以及权限名称示例文件的有效性。
package perconfig

import (
	"os"
	"slices"
	"strings"
	"testing"
	"unicode"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// exampleCatalog 仓库内唯一的权限名称示例，只含虚构门店。
const exampleCatalog = "../uxisolation/testdata/personnel-catalog.example.json"

// outwardActions 本次补入名单的动作，按名单次序排列。
func outwardActions() []string {
	return []string{"card_check", "card_edit", "identity_edit", "pay_approve", "phone_edit", "relation_change"}
}

// checkWithout 登记除指定动作以外的全部动作，返回核对结果。
func checkWithout(t *testing.T, dropped ...string) *CatalogCheckReport {
	t.Helper()
	actions := slices.DeleteFunc(per.PersonnelActionNames(), func(v string) bool { return slices.Contains(dropped, v) })
	writeScopeCatalog(t, []scopecatalog.Catalog{{TenantID: 7, BookID: "11", Version: "v1", Items: catalogItems(actions)}})
	report, err := CheckCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return report
}

// TestPERConfigCatalogOutward 新增动作任缺一项，都要准确报出企业、账套和动作。
func TestPERConfigCatalogOutward(t *testing.T) {
	for _, action := range outwardActions() {
		t.Run(action, func(t *testing.T) {
			report := checkWithout(t, action)
			want := []CatalogMissing{{TenantID: 7, BookID: "11", Action: action}}
			if report.OK || !slices.Equal(report.Missing, want) || len(report.Extra) != 0 {
				t.Fatalf("缺项未准确报出：%+v", report)
			}
		})
	}
}

// TestPERConfigCatalogLegacy 按旧名单配好的目录只报缺新增动作，内部名仍不算多出的事项。
func TestPERConfigCatalogLegacy(t *testing.T) {
	report := checkWithout(t, outwardActions()...)
	var missing []string
	for _, row := range report.Missing {
		missing = append(missing, row.Action)
	}
	if report.OK || !slices.Equal(missing, outwardActions()) || len(report.Extra) != 0 {
		t.Fatalf("旧目录的核对结果不符：%+v", report)
	}
}

// TestPERConfigCatalogExample 示例文件按正式规则读入后没有缺项和多余项。
func TestPERConfigCatalogExample(t *testing.T) {
	raw, err := os.ReadFile(exampleCatalog)
	if err != nil {
		t.Fatal(err)
	}
	// 直接核对原始内容，未知字段和重复字段也会被拒绝。
	writeCatalogFile(t, raw)
	report, err := CheckCatalog()
	if err != nil || !report.OK || len(report.Extra) != 0 {
		t.Fatalf("示例文件不完整：%+v %v", report, err)
	}
	catalogs, err := scopecatalog.LoadAll()
	if err != nil || len(catalogs) != 1 {
		t.Fatalf("示例文件应只有一个虚构账套：%v", err)
	}
	checkExampleNames(t, catalogs[0].Items)
}

// checkExampleNames 每项都用中文名称，重名会让授权人分不清。
func checkExampleNames(t *testing.T, items []scopecatalog.Item) {
	t.Helper()
	seen := map[string]bool{}
	for _, item := range items {
		chinese := strings.ContainsFunc(item.Name, func(r rune) bool { return unicode.Is(unicode.Han, r) })
		// 编号须与动作对应，便于和名单逐项对照。
		if !chinese || seen[item.Name] || item.ID != "per."+item.Action {
			t.Errorf("示例事项的编号或名称不合要求：%s %s", item.ID, item.Name)
		}
		seen[item.Name] = true
	}
}
