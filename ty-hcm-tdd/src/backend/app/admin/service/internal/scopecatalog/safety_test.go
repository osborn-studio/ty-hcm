// 目录文件大小、UTF8、JSON 结构和未知字段的安全验收。
package scopecatalog

import (
	"bytes"
	"reflect"
	"testing"
)

// unsafeCase 描述一份必须整体拒绝的目录字节流。
type unsafeCase struct {
	name string // 用例名称
	data []byte // 恶意或非法内容
}

// unsafeInputs 提供分别违反大小和结构约束的目录。
func unsafeInputs() []unsafeCase {
	invalidUTF8 := bytes.Replace([]byte(validCatalogJSON), []byte("v1"), []byte{0xff}, 1)
	return []unsafeCase{
		{name: "malformed", data: []byte(`[`)},
		{name: "unknown field", data: []byte(`[{"tenantId":10,"bookId":"11","version":"v1","managers":[],"items":[],"extra":true}]`)},
		{name: "nested unknown field", data: []byte(`[{"tenantId":10,"bookId":"11","version":"v1","managers":[{"userId":7,"personKey":"p","extra":0}],"items":[]}]`)},
		{name: "duplicate json field", data: []byte(`[{"tenantId":10,"tenantId":20,"bookId":"11","version":"v1","managers":[],"items":[]}]`)},
		{name: "invalid utf8", data: invalidUTF8},
		{name: "top level null", data: []byte(`null`)},
		{name: "top level object", data: []byte(`{}`)},
		{name: "trailing value", data: []byte(`[] {}`)},
		{name: "over limit", data: paddedCatalog((1 << 20) + 1)},
	}
}

// TestLoadRejectsUnsafeInput 核对任何非法读入都不返回部分目录。
func TestLoadRejectsUnsafeInput(t *testing.T) {
	// 每份输入都写入独立临时目录，避免环境变量相互污染。
	for _, tc := range unsafeInputs() {
		t.Run(tc.name, func(t *testing.T) {
			writeCatalog(t, tc.data)
			got, err := Load(10, 11)
			expectError(t, err, ErrInvalid)
			if !reflect.DeepEqual(got, Catalog{}) {
				t.Fatalf("非法输入泄露了目录：%+v", got)
			}
		})
	}
}

// TestLoadReadFailure 核对目录路径等读取失败被归类为非法输入。
func TestLoadReadFailure(t *testing.T) {
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", t.TempDir())
	got, err := Load(10, 11)
	expectError(t, err, ErrInvalid)
	if !reflect.DeepEqual(got, Catalog{}) {
		t.Fatalf("读取失败泄露了目录：%+v", got)
	}
}

// TestLoadExactSizeLimit 核对恰好 1MiB 的合法 JSON 仍可读取。
func TestLoadExactSizeLimit(t *testing.T) {
	writeCatalog(t, paddedCatalog(1<<20))
	got, err := Load(10, 11)
	expectError(t, err, nil)
	if got.TenantID != 10 || got.BookID != "11" || got.Version != "v1" {
		t.Fatalf("大小边界上的合法目录读取错误：%+v", got)
	}
}

// paddedCatalog 使用合法尾随空白把合成目录填充到指定大小。
func paddedCatalog(size int) []byte {
	data := []byte(validCatalogJSON)
	// 文件内容不合法或大于目标大小时直接返回原内容，交由拒绝用例断言。
	if size <= len(data) {
		return data
	}
	return append(data, bytes.Repeat([]byte(" "), size-len(data))...)
}
