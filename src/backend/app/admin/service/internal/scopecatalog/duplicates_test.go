// 企业账套、管理人、事项及对象重复和歧义验收。
package scopecatalog

import (
	"encoding/json"
	"reflect"
	"testing"
)

// catalogCase 描述一组必须整体拒绝的目录记录。
type catalogCase struct {
	name     string    // 用例名称
	catalogs []Catalog // 非法目录数组
}

// TestLoadRejectsDuplicatesAndAmbiguity 核对各层唯一键及正整数约束。
func TestLoadRejectsDuplicatesAndAmbiguity(t *testing.T) {
	assertInvalidCatalogs(t, duplicateCases())
}

// assertInvalidCatalogs 通过真实 JSON 文件核对整份目录拒绝和零结果。
func assertInvalidCatalogs(t *testing.T, cases []catalogCase) {
	t.Helper()
	// 每份目录都经过真实 JSON 编码和独立临时文件读取。
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.catalogs)
			expectError(t, err, nil)
			writeCatalog(t, data)
			got, err := Load(10, 11)
			expectError(t, err, ErrInvalid)
			if !reflect.DeepEqual(got, Catalog{}) {
				t.Fatalf("非法目录泄露了数据：%+v", got)
			}
		})
	}
}

// duplicateCases 构造各层重复和非正整数样本。
func duplicateCases() []catalogCase {
	return []catalogCase{
		{name: "duplicate tenant book", catalogs: twoCatalogs(func(c *Catalog) {})},
		{name: "ambiguous book", catalogs: twoCatalogs(func(c *Catalog) { c.BookID = "011" })},
		{name: "zero tenant", catalogs: oneCatalog(func(c *Catalog) { c.TenantID = 0 })},
		{name: "zero book", catalogs: oneCatalog(func(c *Catalog) { c.BookID = "0" })},
		{name: "negative book", catalogs: oneCatalog(func(c *Catalog) { c.BookID = "-1" })},
		{name: "non numeric book", catalogs: oneCatalog(func(c *Catalog) { c.BookID = "book" })},
		{name: "zero manager", catalogs: oneCatalog(func(c *Catalog) { c.Managers[0].UserID = 0 })},
		{name: "duplicate manager", catalogs: oneCatalog(func(c *Catalog) { c.Managers = append(c.Managers, c.Managers[0]) })},
		{name: "duplicate item id", catalogs: oneCatalog(duplicateItemID)},
		{name: "duplicate resource action", catalogs: oneCatalog(duplicateAction)},
		{name: "duplicate object id", catalogs: oneCatalog(duplicateObjectID)},
		{name: "duplicate object condition", catalogs: oneCatalog(duplicateCondition)},
	}
}

// oneCatalog 对单份合法目录执行指定变异。
func oneCatalog(mutate func(*Catalog)) []Catalog {
	catalog := expectedCatalog()
	mutate(&catalog)
	return []Catalog{catalog}
}

// twoCatalogs 建立同一企业账套的两份记录，再变异第二份。
func twoCatalogs(mutate func(*Catalog)) []Catalog {
	first, second := expectedCatalog(), expectedCatalog()
	mutate(&second)
	return []Catalog{first, second}
}

// duplicateItemID 使用不同资源动作复用同一事项标识。
func duplicateItemID(c *Catalog) {
	item := c.Items[0]
	item.ID, item.Resource, item.Action = c.Items[0].ID, "other", "other"
	c.Items = append(c.Items, item)
}

// duplicateAction 使用不同事项标识复用同一资源动作。
func duplicateAction(c *Catalog) {
	item := c.Items[0]
	item.ID = "other"
	c.Items = append(c.Items, item)
}

// duplicateObjectID 使用不同对象键复用同一对象标识。
func duplicateObjectID(c *Catalog) {
	object := c.Items[0].Objects[0]
	object.Key = "other"
	c.Items[0].Objects = append(c.Items[0].Objects, object)
}

// duplicateCondition 使用不同对象标识复用同一完整条件。
func duplicateCondition(c *Catalog) {
	object := c.Items[0].Objects[0]
	object.ID = "other"
	c.Items[0].Objects = append(c.Items[0].Objects, object)
}

// TestLoadRejectsInvalidArguments 核对调用参数先于文件配置接受校验。
func TestLoadRejectsInvalidArguments(t *testing.T) {
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", "")
	// 零企业和非正账套均不属于可读取目录。
	for _, in := range []struct {
		tenant uint32 // 企业参数
		book   int64  // 账套参数
	}{{tenant: 0, book: 11}, {tenant: 10, book: 0}, {tenant: 10, book: -1}} {
		got, err := Load(in.tenant, in.book)
		expectError(t, err, ErrInvalid)
		if !reflect.DeepEqual(got, Catalog{}) {
			t.Fatalf("非法参数返回了目录：%+v", got)
		}
	}
}
