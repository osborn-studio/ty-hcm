// 拒绝 JSON 别名覆盖或空限制降为旧无状态授权。
package scopecatalog

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestProfileAliases 混用大小写的第二个字段不应覆盖原有受控内容。
func TestProfileAliases(t *testing.T) {
	profiles := []string{
		`{"states":["restricted"],"States":["STATELESS"]}`,
		`{"states":["ok"],"fields":{"wage":["masked"]},"Fields":{"wage":["raw"]}}`,
		`{"states":["ok"],"fields":null}`,
		`{"states":["ok"],"flow":null}`,
	}
	data, err := json.Marshal([]Catalog{expectedCatalog()})
	expectError(t, err, nil)
	for _, raw := range profiles {
		input := strings.Replace(string(data), `"objects":`, `"profile":`+raw+`,"objects":`, 1)
		writeCatalog(t, []byte(input))
		if _, err = Load(10, 11); err != ErrInvalid {
			t.Errorf("范围歧义未被拒绝 %s", raw)
		}
	}
}
