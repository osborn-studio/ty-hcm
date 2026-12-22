// 完整核准事项在受控目录内定义，不能由成员编辑器自行补充业务能力。
package scopecatalog

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// TestProfileSource 指定自然人范围允许同时限定工资组，字段与流程沿用同一核准项。
func TestProfileSource(t *testing.T) {
	cat := expectedCatalog()
	item := &cat.Items[0]
	item.Profile = &Profile{Fields: map[string][]string{"wage": {"raw", "masked"}}, States: []string{"pending"}, Flow: "review", Node: "manager"}
	item.Objects[0] = Object{ID: "person9", Kind: "PERSON", Key: "p9", Name: "合成人员九", Group: "day"}
	raw, err := json.Marshal([]Catalog{cat})
	expectError(t, err, nil)
	writeCatalog(t, raw)
	got, err := Load(cat.TenantID, 11)
	expectError(t, err, nil)
	if !reflect.DeepEqual(got, cat) {
		t.Fatal("核准内容被改写", got)
	}
	// 规范化不应修改原审批档案或复用可写切片。
	p, err := NormalizeProfile(got.Items[0].Profile)
	expectError(t, err, nil)
	if p.Fields["wage"][0] != "masked" || got.Items[0].Profile.Fields["wage"][0] != "raw" {
		t.Fatal("用途无序或污染核准原件")
	}
}

// TestProfileLegacy 缺省沿用旧目录的严格无字段、无流程、无状态模式。
func TestProfileLegacy(t *testing.T) {
	p, err := NormalizeProfile(nil)
	if err != nil || p.Fields == nil || len(p.Fields) > 0 || !reflect.DeepEqual(p.States, []string{"STATELESS"}) || p.Flow != "" || p.Node != "" {
		t.Fatal("旧目录权限发生变化", p, err)
	}
}

// TestProfileInvalid 使用独立示例拒绝空状态、通配、重复用途或不完整流程。
func TestProfileInvalid(t *testing.T) {
	profiles := []string{
		`null`, `{}`, `{"states":[]}`, `{"states":["*"]}`, `{"states":["ok","ok"]}`,
		`{"states":["ok"],"fields":{"wage":[]}}`, `{"states":["ok"],"fields":{"wage":["read","read"]}}`,
		`{"states":["ok"],"fields":{"*":["raw"]}}`, `{"states":["ok"],"fields":{"wage":["all"]}}`,
		`{"states":["ok"],"flow":"approve"}`, `{"states":["ok"],"node":"manager"}`,
		`{"states":["ok"],"flow":"admin","node":"manager"}`, `{"states":["ok"],"other":true}`,
	}
	data, err := json.Marshal([]Catalog{expectedCatalog()})
	expectError(t, err, nil)
	for _, raw := range profiles {
		input := strings.Replace(string(data), `"objects":`, `"profile":`+raw+`,"objects":`, 1)
		writeCatalog(t, []byte(input))
		_, err = Load(10, 11)
		if err != ErrInvalid {
			t.Fatalf("非法授权未拒绝 %s", raw)
		}
	}
}
