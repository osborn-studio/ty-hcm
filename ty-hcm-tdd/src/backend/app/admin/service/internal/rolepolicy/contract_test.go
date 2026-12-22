// 核准目录不得向用户泄露管理人身份或丢失账套大整数。
package rolepolicy

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestCatalogWire 业务模板与可授目录使用同样的账套编码。
func TestCatalogWire(t *testing.T) {
	const book = 9007199254740993
	v := View{Catalogs: []Catalog{{BookID: book, SourceVersion: "v1"}}, Current: []Rule{{BookID: book}}}
	data, err := json.Marshal(v)
	if err != nil || strings.Count(string(data), `"bookId":"9007199254740993"`) != 2 || strings.Contains(string(data), "managers") {
		t.Fatal("目录标识或对外字段不符合要求", err)
	}
}
