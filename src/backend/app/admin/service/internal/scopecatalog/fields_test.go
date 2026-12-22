// 目录文本、标识符、对象类型和平台资源边界验收。
package scopecatalog

import (
	"encoding/json"
	"strings"
	"testing"
)

// fieldMutation 将一个非法标识符写入指定目录字段。
type fieldMutation struct {
	name string                 // 字段名称
	set  func(*Catalog, string) // 字段写入函数
}

// TestLoadRejectsInvalidFields 核对所有文本和平台资源安全规则。
func TestLoadRejectsInvalidFields(t *testing.T) {
	assertInvalidCatalogs(t, textCases())
	assertInvalidCatalogs(t, identifierCases())
	assertInvalidCatalogs(t, platformCases())
}

// textCases 覆盖必填空白、字符上限、对象类型及 SELF 固定键。
func textCases() []catalogCase {
	return []catalogCase{
		{name: "blank version", catalogs: oneCatalog(func(c *Catalog) { c.Version = " " })},
		{name: "long version", catalogs: oneCatalog(func(c *Catalog) { c.Version = strings.Repeat("版", 65) })},
		{name: "blank person", catalogs: oneCatalog(func(c *Catalog) { c.Managers[0].PersonKey = "" })},
		{name: "long person", catalogs: oneCatalog(func(c *Catalog) { c.Managers[0].PersonKey = strings.Repeat("人", 65) })},
		{name: "blank item name", catalogs: oneCatalog(func(c *Catalog) { c.Items[0].Name = " " })},
		{name: "long item name", catalogs: oneCatalog(func(c *Catalog) { c.Items[0].Name = strings.Repeat("名", 121) })},
		{name: "blank object name", catalogs: oneCatalog(func(c *Catalog) { c.Items[0].Objects[0].Name = "" })},
		{name: "long object name", catalogs: oneCatalog(func(c *Catalog) { c.Items[0].Objects[0].Name = strings.Repeat("名", 121) })},
		{name: "blank object key", catalogs: oneCatalog(func(c *Catalog) { c.Items[0].Objects[0].Key = " " })},
		{name: "long object key", catalogs: oneCatalog(func(c *Catalog) { c.Items[0].Objects[0].Key = strings.Repeat("键", 65) })},
		{name: "unknown kind", catalogs: oneCatalog(func(c *Catalog) { c.Items[0].Objects[0].Kind = "store" })},
		{name: "self key mismatch", catalogs: oneCatalog(func(c *Catalog) { c.Items[0].Objects[1].Key = "self" })},
		{name: "blank group", catalogs: oneCatalog(func(c *Catalog) { c.Items[0].Objects[0].Group = " " })},
		{name: "long group", catalogs: oneCatalog(func(c *Catalog) { c.Items[0].Objects[0].Group = strings.Repeat("组", 65) })},
		{name: "invalid other tenant", catalogs: invalidOtherTenant()},
	}
}

// invalidOtherTenant 在非目标企业放置非法版本，验证筛选前全量拒绝。
func invalidOtherTenant() []Catalog {
	target, other := expectedCatalog(), expectedCatalog()
	other.TenantID, other.Version = 20, ""
	return []Catalog{target, other}
}

// identifierCases 对事项ID、对象ID、Resource、Action 应用同一字符契约。
func identifierCases() []catalogCase {
	values := []struct {
		name  string // 非法值类别
		value string // 非法值
	}{{"blank", ""}, {"long", strings.Repeat("a", 49)}, {"colon", "a:b"}, {"slash", "a/b"}, {"unicode", "事项"}}
	var cases []catalogCase
	// 每个字段都测试空白、超长、冒号、路径分隔符和非 ASCII。
	for _, field := range identifierFields() {
		for _, value := range values {
			field, value := field, value
			cases = append(cases, catalogCase{name: field.name + " " + value.name,
				catalogs: oneCatalog(func(c *Catalog) { field.set(c, value.value) })})
		}
	}
	return cases
}

// identifierFields 返回四类受限标识符的写入器。
func identifierFields() []fieldMutation {
	return []fieldMutation{
		{name: "item id", set: func(c *Catalog, v string) { c.Items[0].ID = v }},
		{name: "resource", set: func(c *Catalog, v string) { c.Items[0].Resource = v }},
		{name: "action", set: func(c *Catalog, v string) { c.Items[0].Action = v }},
		{name: "object id", set: func(c *Catalog, v string) { c.Items[0].Objects[0].ID = v }},
	}
}

// platformCases 覆盖保留资源及其大小写和分隔符前缀绕过。
func platformCases() []catalogCase {
	values := []string{"PLAT", "PLATFORM", "ADMIN", "IAM", "plat", "Platform", "iam.view", "admin-hr", "plat_x", "platform.a"}
	cases := make([]catalogCase, 0, len(values))
	// 每个保留词或保留前缀都写入 Resource。
	for _, value := range values {
		value := value
		cases = append(cases, catalogCase{name: "platform " + value,
			catalogs: oneCatalog(func(c *Catalog) { c.Items[0].Resource = value })})
	}
	return cases
}

// TestLoadAcceptsBoundaryValuesAndAllKinds 核对字符上限按字符计数且六种 Kind 可用。
func TestLoadAcceptsBoundaryValuesAndAllKinds(t *testing.T) {
	catalog := boundaryCatalog()
	data, err := json.Marshal([]Catalog{catalog})
	expectError(t, err, nil)
	writeCatalog(t, data)
	got, err := Load(10, 11)
	expectError(t, err, nil)
	if got.Version != catalog.Version || got.ManagerKey(8) != "person-7" || len(got.Items) != 1 || len(got.Items[0].Objects) != 6 {
		t.Fatalf("合法边界或共享人员键被拒绝：%+v", got)
	}
}

// boundaryCatalog 构造所有长度上限、允许前缀和共享自然人键的合法目录。
func boundaryCatalog() Catalog {
	catalog := expectedCatalog()
	catalog.Version = strings.Repeat("版", 64)
	catalog.Managers[0].PersonKey = strings.Repeat("人", 64)
	catalog.Managers[1].PersonKey = "person-7"
	item := &catalog.Items[0]
	item.ID, item.Name = strings.Repeat("A", 48), strings.Repeat("名", 120)
	item.Resource, item.Action = "PLATO", "ADMIN"
	item.Objects = boundaryObjects()
	return catalog
}

// boundaryObjects 返回六种合法类型，并覆盖对象键、名称和工资组上限。
func boundaryObjects() []Object {
	kinds := []string{"GROUP", "COMPANY", "DEPARTMENT", "STORE", "PAY_GROUP", "SELF"}
	objects := make([]Object, 0, len(kinds))
	// 每个 Kind 使用独立对象ID和键，SELF 使用固定大写键。
	for _, kind := range kinds {
		key := kind
		if kind == "SELF" {
			key = "SELF"
		}
		objects = append(objects, Object{ID: kind, Name: "合成对象", Kind: kind, Key: key})
	}
	objects[0].ID = strings.Repeat("o", 48)
	objects[0].Name = strings.Repeat("名", 120)
	objects[0].Key = strings.Repeat("键", 64)
	objects[0].Group = strings.Repeat("组", 64)
	return objects
}

// TestLoadAllowsEmptyObjects 核对事项存在但空对象集合不授予数据。
func TestLoadAllowsEmptyObjects(t *testing.T) {
	catalogs := oneCatalog(func(c *Catalog) { c.Items[0].Objects = nil })
	data, err := json.Marshal(catalogs)
	expectError(t, err, nil)
	writeCatalog(t, data)
	got, err := Load(10, 11)
	expectError(t, err, nil)
	if len(got.Items) != 1 || len(got.Items[0].Objects) != 0 {
		t.Fatalf("空对象集合读取错误：%+v", got)
	}
}
