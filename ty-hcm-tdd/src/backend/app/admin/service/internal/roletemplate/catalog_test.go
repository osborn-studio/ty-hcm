// 授权详情复用角色模板目录展示，不复制隐藏的员工关联、管理人员键或原始对象键。
package roletemplate

import (
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// TestProfileShared 单账套输出沿用相同的核准目录字段，账套编号按原字符串传递。
func TestProfileShared(t *testing.T) {
	fields := &scopecatalog.Profile{Fields: map[string][]string{"wage": {"masked"}}, States: []string{"ready"}}
	item := scopecatalog.Item{ID: "salary", Name: "薪资", Resource: "pay", Action: "view", Profile: fields}
	catalog := scopecatalog.Catalog{TenantID: 1, BookID: "9007199254740993", Version: "v1", Items: []scopecatalog.Item{item},
		Managers: []scopecatalog.Manager{{UserID: 3, PersonKey: "approved-key"}}}
	out := Catalog(catalog)
	if out == nil || out.BookId != catalog.BookID || len(out.Items) != 1 || len(out.Items[0].Fields) != 1 || strings.Contains(out.String(), "approved-key") {
		t.Fatal("丢失核准事项或披露身份", out)
	}
}
