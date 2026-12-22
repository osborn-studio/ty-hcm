// 仅允许核准文件按企业及稳定角色标识精确匹配。
package roletemplate

import (
	"go-wind-admin/app/admin/service/internal/roles"
	"os"
	"path/filepath"
	"testing"
)

// TestApproval 缺失、重复、未核准、混淆同名账号、拼接文档及损坏内容皆不提供可恢复权限。
func TestApproval(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.json")
	t.Setenv("PLAT_ROLE_TEMPLATE_FILE", path)
	row := roles.Row{ID: 2, Code: "hcm:hr", Kind: "PRESET"}
	rec := `{"tenantId":1,"roleId":2,"code":"hcm:hr","kind":"PRESET","version":"r1","batch":"B0","evidence":"approved","rules":[]}`
	for _, src := range []string{"[" + rec + "," + rec + "]", "[" + rec + "]{}", "[{}]", "null", "[invalid]", `[{"tenantId":9,"tenantId":1,"roleId":2,"code":"hcm:hr","kind":"PRESET","version":"r1","batch":"B0","evidence":"a","rules":[]}]`} {
		if err := os.WriteFile(path, []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := approved(1, row); err == nil {
			t.Fatal("非法核准资料仍可办理")
		}
	}
	if err := os.WriteFile(path, []byte("["+rec+"]"), 0600); err != nil {
		t.Fatal(err)
	}
	checkApprovedVersion(t, row)
}

// checkApprovedVersion 确认不同客户和稳定编码的模板互不可用。
func checkApprovedVersion(t *testing.T, row roles.Row) {
	t.Helper()
	got, err := approved(1, row)
	if err != nil || got.Version != "r1" {
		t.Fatal("核准版本未载入", err)
	}
	other, err := approved(2, row)
	if err != nil || other.Version != "" {
		t.Fatal("跨企业返回默认模板")
	}
	row.Code = "different"
	if _, err = approved(1, row); err == nil {
		t.Fatal("编码冲突后仍可恢复")
	}
}
