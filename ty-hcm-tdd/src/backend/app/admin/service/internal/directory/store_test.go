// 通用目录的授权、版本和字段保护回归。
package directory

import (
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"testing"
)

// TestDirectoryMask 确认显式修改和未传之间有区别。
func TestDirectoryMask(t *testing.T) {
	op := Operation{ID: 3, Mask: []string{"name", "roleIds"}}
	if op.Has("username") || !op.Has("roleIds") {
		t.Fatal("部分更新会覆盖无关字段")
	}
	// 字段掩码不能修改其他资源的字段。
	if err := validateChange("org", &api.DirectoryChange{Id: 3, Data: &api.DirectoryItem{Name: "测试"}, RequestKey: "dept-test", ExpectedVersion: "0", UpdateMask: []string{"roleIds"}}); err == nil {
		t.Fatal("错误掩码被接受")
	}
}

// TestDirectoryGuard 禁止单独使用写权限或跨资源借权。
func TestDirectoryGuard(t *testing.T) {
	codes := []string{"directory:user:write", "directory:role:read"}
	if Allowed(codes, "user", true) || Allowed(codes, "role", true) || !Allowed(codes, "role", false) {
		t.Fatal("权限组合错误")
	}
}

// TestDirectoryPage 一个分支翻页时总数不得退化为当前页长度。
func TestDirectoryPage(t *testing.T) {
	rows := []*api.DirectoryItem{{Id: 3}, {Id: 5}, {Id: 7}}
	out := pageRows(rows, &api.DirectoryQuery{Page: 2, PageSize: 2})
	if len(out.Items) != 1 || out.Total != 3 || out.Items[0].Id != 7 {
		t.Fatal("分页错误")
	}
}
