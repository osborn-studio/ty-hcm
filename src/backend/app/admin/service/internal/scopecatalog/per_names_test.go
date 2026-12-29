// 人事目录兼容旧文件，同类名称编号必须唯一。
package scopecatalog

import "testing"

// TestPERPage0003Catalog 验证缺省段、跨类同号与段内重复。
func TestPERPage0003Catalog(t *testing.T) {
	const start = `[{"tenantId":1,"bookId":"2","version":"v1"`
	const item = `{"id":"a","name":"甲"}`
	for _, part := range []string{"payGroups", "worksites"} {
		// 缺省和有效段可读。
		for _, body := range []string{"", `,"payGroups":[` + item + `],"worksites":[` + item + `]`} {
			writeCatalog(t, []byte(start+body+`}]`))
			_, err := Load(1, 2)
			expectError(t, err, nil)
		}
		// 缺号或同类重号拒绝整个文件。
		for _, bad := range []string{item + "," + item, `{"name":"甲"}`} {
			writeCatalog(t, []byte(start+`,"`+part+`":[`+bad+`]}]`))
			_, err := Load(1, 2)
			expectError(t, err, ErrInvalid)
		}
	}
}
