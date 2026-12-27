// 分页不能越过未锁定的下一个企业。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"slices"
	"testing"
)

// TestPER0064TenantPage 交错的企业分批进入各自独立事务。
func TestPER0064TenantPage(t *testing.T) {
	rows := []*ent.HcmPerArtifact{{ID: 3, TenantID: 1}, {ID: 6, TenantID: 1}, {ID: 9, TenantID: 2}, {ID: 17, TenantID: 1}}
	ids, next := exportTenantPage(rows)
	if next != 6 || !slices.Equal(ids, []int64{3, 6}) {
		t.Fatal("跨企业或提前结束")
	}
	ids, next = exportTenantPage(rows[2:])
	if next != 9 || !slices.Equal(ids, []int64{9}) {
		t.Fatal("跳过其他企业")
	}
	ids, next = exportTenantPage(rows[3:])
	if next != 0 || !slices.Equal(ids, []int64{17}) {
		t.Fatal("尾页游标")
	}
}
