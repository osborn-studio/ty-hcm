// 上限以核准目录、当前管理人和角色版本为准，确认前不写入。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"go-wind-admin/pkg/entgo/viewer"
)

// allocationCase 保存管理人的会话、已启用角色和当前隔离目录。
type allocationCase struct {
	*fixture        // 已登录的管理端
	roleID   uint32 // 企业自定义角色
	source   object // 测试核准目录
}

// newAllocationCase 通过实际角色接口建立可分配的自定义角色。
func newAllocationCase(t *testing.T) *allocationCase {
	t.Helper()
	f := accountFixture(t)
	catalog(t, f, "scope")
	c := &allocationCase{fixture: f}
	c.source = c.storeCatalog(t)
	c.publish(t)
	c.roleID = c.createRole(t, "门店店长")
	return c
}

// storeCatalog 只有本账套管理员可转授。两个门店使用彼此独立的稳定键。
func (c *allocationCase) storeCatalog(t *testing.T) object {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	book := c.db.Client.HcmBook.Query().OnlyX(ctx)
	admin := c.call(t, "me", nil, 200)
	manager := object{"userId": admin["id"], "personKey": "admin-verified"}
	// 查看和复核选用同样的对象，但分属不同业务事项。
	stores := []object{
		{"id": "a", "kind": "STORE", "name": "一店", "key": "S1", "group": ""},
		{"id": "b", "kind": "STORE", "name": "二店", "key": "S2", "group": ""},
	}
	items := []object{
		{"id": "view", "name": "排班查看", "resource": "schedule", "action": "view", "objects": stores},
		{"id": "review", "name": "排班复核", "resource": "schedule", "action": "review", "objects": stores},
	}
	return object{"tenantId": book.TenantID, "bookId": fmt.Sprint(book.ID), "version": "v1", "managers": []object{manager}, "items": items}
}

// publish 每次更新核准事实都使用新的隔离文件。
func (c *allocationCase) publish(t *testing.T) {
	t.Helper()
	data, err := json.Marshal([]object{c.source})
	ensure(t, err)
	file := filepath.Join(t.TempDir(), "scopes.json")
	ensure(t, os.WriteFile(file, data, 0600))
	t.Setenv("PLAT_SCOPE_CATALOG_FILE", file)
}

// createRole 先建草稿，再按真实版本核准启用。
func (c *allocationCase) createRole(t *testing.T, name string) uint32 {
	t.Helper()
	draft := c.roleChange(t, object{"name": name, "description": "按事项配置独立门店范围", "action": "CREATE"})
	row := c.roleChange(t, object{"id": draft["id"], "expectedVersion": draft["version"], "action": "ENABLE"})
	return uint32(row["id"].(float64))
}

// roleChange 角色动作都要在预览版本下办理。
func (c *allocationCase) roleChange(t *testing.T, in object) object {
	t.Helper()
	in["requestKey"] = rand.Text()
	in["reason"] = "门店角色隔离测试"
	in["guardVersion"] = c.call(t, "hcm/roles/preview", in, 200)["guardVersion"]
	return c.call(t, "hcm/roles/change", in, 200)
}

// path 用账号编号定位人员。零表示只读角色上限。
func (c *allocationCase) path(user uint32) string {
	path := fmt.Sprintf("%s?roleId=%d", allocationPath, c.roleID)
	if user > 0 {
		path += fmt.Sprintf("&userId=%d", user)
	}
	return path
}

// choice 客户端只能传核准事项编号与对象编号。
func choice(item string, ids ...string) object {
	return object{"itemId": item, "objectIds": append([]string{}, ids...)}
}

// input 依次从最新详情取得授权版本及核准目录版本。
func (c *allocationCase) input(t *testing.T, user uint32, choices ...object) object {
	t.Helper()
	view := c.call(t, c.path(user), nil, 200)
	in := object{"userId": user, "roleId": c.roleID, "guardVersion": view["guardVersion"], "sourceVersion": view["sourceVersion"],
		"reason": "调整门店职责", "requestKey": rand.Text()}
	// 撤销不附带对象和期限。
	if user > 0 && len(choices) == 0 {
		in["action"] = "REVOKE"
		return in
	}
	in["action"], in["choices"] = "ASSIGN", choices
	duration := 24 * time.Hour
	if user == 0 {
		in["action"], duration = "LIMIT", 36*time.Hour
	}
	in["until"] = time.Now().UTC().Add(duration).Format(time.RFC3339)
	return in
}

// review 只将原动作、身份、请求号和预览票据带到确认界面。
func (c *allocationCase) review(t *testing.T, in object) object {
	t.Helper()
	p := c.call(t, allocationPreview, in, 200)
	if p["ticket"] == nil || p["ticket"] == "" || p["guardVersion"] != in["guardVersion"] {
		t.Fatal("无效的预览凭证或版本")
	}
	return object{"roleId": in["roleId"], "userId": in["userId"], "action": in["action"], "requestKey": in["requestKey"], "ticket": p["ticket"]}
}

// save 执行一次完整预览确认。
func (c *allocationCase) save(t *testing.T, user uint32, choices ...object) object {
	t.Helper()
	cmd := c.review(t, c.input(t, user, choices...))
	return c.call(t, allocationChange, cmd, 200)
}

// assertSelection 读回角色上限或个人选择。按原始编号比对，不依赖目录顺序。
func assertSelection(t *testing.T, view object, item string, want ...string) {
	t.Helper()
	field := "limit"
	if view["userId"] != float64(0) {
		field = "selected"
	}
	// 按事项区分同一门店的查看与复核。
	for _, entry := range view["items"].([]any) {
		row := entry.(object)
		if row["id"] != item {
			continue
		}
		// 只比较该事项内的数据对象，不与其他动作混合。
		got := selectedKeys(row[field].([]any))
		if !slices.Equal(got, want) {
			t.Fatalf("%s %s 期望 %v，实际 %v", item, field, want, got)
		}
		return
	}
	t.Fatalf("缺少事项 %s", item)
}

// selectedKeys 使用稳定标识比较结果，不依赖同名对象的返回顺序。
func selectedKeys(values []any) []string {
	var keys []string
	for _, value := range values {
		keys = append(keys, value.(string))
	}
	slices.Sort(keys)
	return keys
}

// TestAllocationLimitsHTTP 确认前为空，保存后只有指定事项获得上限。
func TestAllocationLimitsHTTP(t *testing.T) {
	c := newAllocationCase(t)
	in := c.input(t, 0, choice("view", "a", "b"))
	cmd := c.review(t, in)
	before := c.call(t, c.path(0), nil, 200)
	assertSelection(t, before, "view")
	if before["sourceVersion"] != "v1" || before["guardVersion"] != in["guardVersion"] {
		t.Fatal("预览修改了配置版本")
	}
	// 回执和回读版本相同，且与旧版不同。
	saved := c.call(t, allocationChange, cmd, 200)
	after := c.call(t, c.path(0), nil, 200)
	if saved["guardVersion"] == in["guardVersion"] || saved["guardVersion"] != after["guardVersion"] {
		t.Fatal("上限版本未同步")
	}
	assertSelection(t, after, "view", "a", "b")
	assertSelection(t, after, "review")
}
